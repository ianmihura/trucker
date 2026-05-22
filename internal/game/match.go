package game

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"time"
	"trucker/internal/game/rules"
)

// Match is the complete, authoritative game state. It is mutated only by Apply.
type Match struct {
	ID      string
	Players []*PlayerState // length 2..9; all seats filled at match start
	Dealer  uint8          // rotates anticlockwise each hand
	SB, BB  int            // blind sizes

	Muestra *Card // nil unless playing with muestra (UY rules)

	MainPot   int
	EnvidoPot int

	Stage     Stage
	ActorSeat uint8

	CurrentBet     int
	OpenRaiserSeat uint8 // seat that interrupted card play with Raise; 255 = none; for resuming action
	LastRaiserSeat uint8 // last player to Raise; 255 = none/unopened (envido or truco); for closing betting round
	AskEnvidoOpen  bool  // envido pot can still accept new bets
	EnvidoSettled  bool  // envido was played this hand (pot may be 0)

	Tricks       [3]TrickResult
	EnvidoScores []EnvidoScore // len == len(Players); 255 = undeclared

	History          []Action // append-only; never projected
	HandHistoryStart int      // index into History where the current hand began

	CState  State   // runtime FSM state
	StateID StateID // serialisable mirror of CState.StateID()

	Deadline time.Time
	Timeouts map[StateID]time.Duration

	// SB/BB seats frozen at StartHand; stable for the whole hand even if new
	// players sit mid-hand (which would shift the live BlindSeats() result).
	handSBSeat uint8
	handBBSeat uint8

	// saved when entering EnvidoBetting; restored on resolution
	preEnvidoStateID   StateID
	preEnvidoStage     Stage
	preEnvidoActorSeat uint8
	// snapshot of truco betting round taken just before envido opens
	preEnvidoCurrentBet int
	preEnvidoLastRaiser uint8
	preEnvidoBets       []int // per-seat BetThisRound, indexed by Players slice

	// envido winner tracking (set during Announcing)
	envidoWinnerSeat  uint8
	envidoWinnerScore EnvidoScore
	envidoWinnerHand  []Card // full original hand stored when pot is awarded

	withMuestra  bool
	rng          *rand.Rand
	DefaultStack int // starting chip count assigned to players when they sit
}

// NewMatch creates a match ready for the first StartHand call.
func NewMatch(players []*PlayerState, sb, bb, defaultStack int, withMuestra bool, rng *rand.Rand) *Match {
	if defaultStack <= 0 {
		defaultStack = 1000
	}
	if rng == nil {
		rng = rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	}
	m := &Match{
		Players:        players,
		SB:             sb,
		BB:             bb,
		DefaultStack:   defaultStack,
		withMuestra:    withMuestra,
		rng:            rng,
		Dealer:         0,
		LastRaiserSeat: 255,
		OpenRaiserSeat: 255,
		ActorSeat:      255,
		Timeouts: map[StateID]time.Duration{
			StatePlaying:       30 * time.Second,
			StateTrucoBetting:  20 * time.Second,
			StateEnvidoBetting: 20 * time.Second,
		},
	}
	m.resetEnvidoScores()
	m.bindStates()
	return m
}

// HandSBSeat returns the frozen small blind seat for this hand.
func (m *Match) HandSBSeat() uint8 { return m.handSBSeat }

// HandBBSeat returns the frozen big blind seat for this hand.
func (m *Match) HandBBSeat() uint8 { return m.handBBSeat }

func (m *Match) resetDeadline() {
	dur, ok := m.Timeouts[m.StateID]
	if !ok {
		dur = 30 * time.Second
	}
	m.Deadline = time.Now().Add(dur)
}

// CheckTimers is called periodically. If the deadline has passed, it dispatches
// an auto-action for the current actor.
func (m *Match) CheckTimers() []Event {
	if m.Deadline.IsZero() || time.Now().Before(m.Deadline) || m.ActorSeat == 255 {
		return nil
	}

	// Deadline passed. Build auto-action.
	var a Action
	a.Seat = m.ActorSeat

	switch m.StateID {
	case StatePlaying:
		// Auto-play lowest card.
		card := m.lowestCardInHand(m.ActorSeat)
		if card == nil {
			// Should not happen if it's their turn in Playing.
			return nil
		}
		a.Kind = PlayCard
		a.Card = card

	case StateTrucoBetting, StateEnvidoBetting:
		// Auto-fold if they owe chips, else auto-check.
		p := m.Players[m.ActorSeat]
		if p != nil && m.CurrentBet > p.BetThisRound {
			a.Kind = Fold
		} else {
			a.Kind = Check
		}

	default:
		// No auto-action defined for other states (e.g. End).
		return nil
	}

	// Apply the auto-action.
	evs, err := m.Apply(a)
	if err != nil {
		// Log error but don't panic; just clear deadline.
		m.Deadline = time.Time{}
		return nil
	}

	// Prepend a TurnTimedOut event so the UI knows why this happened.
	return append([]Event{{Kind: EvTurnTimedOut, Seat: uint8(a.Seat)}}, evs...)
}

func (m *Match) lowestCardInHand(seat uint8) *Card {
	p := m.Players[seat]
	if p == nil || len(p.Hand) == 0 {
		return nil
	}
	// Copy value, not pointer — returning &p.Hand[i] would alias the slice
	// backing array and corrupt the card after applyPlayCard shifts elements.
	lowest := p.Hand[0]
	for i := 1; i < len(p.Hand); i++ {
		if rules.TRUCO[p.Hand[i]] < rules.TRUCO[lowest] {
			lowest = p.Hand[i]
		}
	}
	return &lowest
}

func (m *Match) seatedCount() int {
	n := 0
	for _, p := range m.Players {
		if p != nil {
			n++
		}
	}
	return n
}

// getPlayerFullHand returns the complete original hand for envido calculation
// This combines both played and remaining cards to ensure fair envido scoring
func (m *Match) getPlayerFullHand(seat uint8) []Card {
	p := m.Players[seat]
	if p == nil {
		return nil
	}
	
	// Reconstruct the full original hand: played + remaining
	fullHand := make([]Card, 0, len(p.Played)+len(p.Hand))
	fullHand = append(fullHand, p.Played...)
	fullHand = append(fullHand, p.Hand...)
	return fullHand
}

func (m *Match) resetEnvidoScores() {
	m.EnvidoScores = make([]EnvidoScore, len(m.Players))
	for i := range m.EnvidoScores {
		m.EnvidoScores[i] = EnvidoUndeclared
	}
}

func (m *Match) resetBettingRound() {
	for _, p := range m.Players {
		if p != nil {
			p.BetThisRound = 0
			p.TrucoActed = false
		}
	}
	m.CurrentBet = 0
	m.LastRaiserSeat = 255
}

func (m *Match) bindStates() {
	m.CState = &TrucoBettingState{match: m}
	m.StateID = StateTrucoBetting
}

// Apply is the single mutator of Match. It delegates to the current FSM state.
func (m *Match) Apply(a Action) ([]Event, error) {
	if a.Kind == Sit {
		return m.ApplySit(a)
	}

	if m.Stage == Settled {
		return nil, fmt.Errorf("hand is settled")
	}

	evs, err := m.CState.Apply(m, a)
	if err != nil {
		return nil, err
	}
	m.History = append(m.History, a)
	m.StateID = m.CState.StateID()
	m.resetDeadline()
	return evs, nil
}

func (m *Match) ApplySit(a Action) ([]Event, error) {
	if int(a.Seat) >= len(m.Players) {
		return nil, fmt.Errorf("invalid seat")
	}
	if m.Players[a.Seat] != nil {
		return nil, fmt.Errorf("seat already occupied")
	}
	// Verify player not already seated
	for _, p := range m.Players {
		if p != nil && p.ID == a.PlayerID {
			return nil, fmt.Errorf("player already seated")
		}
	}

	m.Players[a.Seat] = &PlayerState{
		ID:     a.PlayerID,
		Name:   a.PlayerName,
		Seat:   uint8(a.Seat),
		Chips:  m.DefaultStack,
		Folded: true, // Folded until next hand
	}

	evs := []Event{{Kind: EvPlayerSat, Seat: uint8(a.Seat)}}

	if m.seatedCount() >= 2 && m.ActorSeat == 255 {
		evs = append(evs, m.StartHand()...)
	}

	return evs, nil
}

// SeatOf returns the seat index for playerID, or 255 if not seated.
func (m *Match) SeatOf(playerID string) uint8 {
	for _, p := range m.Players {
		if p != nil && p.ID == playerID {
			return p.Seat
		}
	}
	return 255
}

// StartHand resets per-hand state, deals, posts blinds, and enters TrucoBetting.
// Returns the events that should be broadcast for this hand start.
func (m *Match) StartHand() []Event {
	m.HandHistoryStart = len(m.History)

	// Rotate dealer anticlockwise to the next occupied seat.
	m.Dealer = m.nextOccupiedSeatAfter(m.Dealer)

	// Reset per-hand player state.
	for _, p := range m.Players {
		if p == nil {
			continue
		}
		p.Hand = p.Hand[:0]
		p.Played = p.Played[:0]
		p.Folded = false
		p.EnvidoFolded = false
		p.EnvidoCommitted = 0
		p.EnvidoActed = false
		p.TrucoActed = false
		p.BetThisRound = 0
		p.EnvidoBlind = 0
		p.CommittedThisHand = 0
	}

	// Reset match state.
	m.MainPot = 0
	m.EnvidoPot = 0
	m.Tricks = [3]TrickResult{}
	m.resetEnvidoScores()
	m.AskEnvidoOpen = true
	m.EnvidoSettled = false
	m.CurrentBet = 0
	m.LastRaiserSeat = 255
	m.OpenRaiserSeat = 255
	m.handSBSeat = 255
	m.handBBSeat = 255
	m.preEnvidoActorSeat = 255
	m.preEnvidoCurrentBet = 0
	m.preEnvidoLastRaiser = 255
	m.preEnvidoBets = nil
	m.envidoWinnerSeat = 255
	m.envidoWinnerScore = EnvidoUndeclared
	m.envidoWinnerHand = nil

	// Shuffle and deal.
	deck := Shuffle(NewDeck(), m.rng)

	sc := m.seatedCount()
	if sc < 2 {
		return nil // Not enough players to start
	}

	result := Deal(deck, sc, m.withMuestra)
	handIdx := 0
	for _, p := range m.Players {
		if p == nil {
			continue
		}
		h := result.Hands[handIdx]
		p.Hand = make([]Card, len(h))
		copy(p.Hand, h)
		handIdx++
	}
	m.Muestra = result.Muestra

	// Determine blind seats and freeze them for the duration of this hand.
	// BlindSeats() uses seatedCount(), which changes as bots join mid-hand;
	// storing the seats here prevents the close condition from drifting.
	sbSeat, bbSeat := m.BlindSeats()
	m.handSBSeat = sbSeat
	m.handBBSeat = bbSeat

	// Post blinds.
	m.postBlind(sbSeat, m.SB, false)
	m.postBlind(bbSeat, m.BB, false) // Main blind
	m.postBlind(bbSeat, m.BB, true)  // Envido blind

	// Pre-flop first actor: seat after BB (anticlockwise = +1).
	m.Stage = PreFlop
	m.CurrentBet = m.BB
	// No voluntary raise yet — LastRaiserSeat and OpenRaiserSeat stays 255. The round closes when
	// the BB acts (without raising), or when a voluntary raise occurs and the
	// orbit returns to the raiser.
	m.OpenRaiserSeat = 255
	m.LastRaiserSeat = 255
	m.ActorSeat = m.nextActiveSeatAfter(bbSeat)

	// Enter truco betting.
	m.CState = &TrucoBettingState{match: m}
	m.StateID = StateTrucoBetting

	evs := []Event{
		{Kind: EvNewHandStarted},
		{Kind: EvDealt},
		{Kind: EvBlindsPosted, Seat: sbSeat, Amount: m.SB},
		{Kind: EvBlindsPosted, Seat: bbSeat, Amount: m.BB},
	}
	return evs
}

// postBlind deducts chips and records the blind commitment.
// The envido blind does not count toward BetThisRound (which tracks the truco
// betting round); only the main blind sets the call floor for truco.
func (m *Match) postBlind(seat uint8, amount int, isEnvido bool) {
	p := m.Players[seat]
	actual := min(p.Chips, amount) // all-in blind
	p.Chips -= actual
	if isEnvido {
		m.EnvidoPot += actual
		p.EnvidoBlind = actual
		p.EnvidoCommitted += actual
	} else {
		p.CommittedThisHand += actual
		p.BetThisRound += actual
		m.MainPot += actual
		p.TrucoActed = true
	}
}

// BlindSeats returns (SB seat, BB seat) for the current dealer position.
// It skips empty chairs.
func (m *Match) BlindSeats() (sb, bb uint8) {
	if m.seatedCount() == 2 {
		// Heads-up: dealer = SB.
		sb = m.Dealer
		bb = m.nextOccupiedSeatAfter(sb)
	} else {
		sb = m.nextOccupiedSeatAfter(m.Dealer)
		bb = m.nextOccupiedSeatAfter(sb)
	}
	return
}

func (m *Match) nextOccupiedSeatAfter(from uint8) uint8 {
	n := uint8(len(m.Players))
	for i := uint8(1); i <= n; i++ {
		s := (from + i) % n
		if m.Players[s] != nil {
			return s
		}
	}
	return from // Should not happen if seatedCount >= 1
}

// nextActiveSeatAfter returns the next seated player who hasn't folded (truco fold).
func (m *Match) nextActiveSeatAfter(from uint8) uint8 {
	n := uint8(len(m.Players))
	for i := uint8(1); i <= n; i++ {
		s := (from + i) % n
		if m.Players[s] != nil && !m.Players[s].Folded {
			return s
		}
	}
	return 255
}

// nextEnvidoActiveSeatAfter returns the next player still in the envido pot
// (neither truco-folded nor envido-folded).
func (m *Match) nextEnvidoActiveSeatAfter(from uint8) uint8 {
	n := uint8(len(m.Players))
	for i := uint8(1); i <= n; i++ {
		s := (from + i) % n
		p := m.Players[s]
		if p != nil && !p.Folded && !p.EnvidoFolded {
			return s
		}
	}
	return 255
}

// nextBettingActiveSeatAfter skips folded AND 0-chip players.
// Use when advancing the actor inside TrucoBetting so broke all-ins are bypassed.
func (m *Match) nextBettingActiveSeatAfter(from uint8) uint8 {
	n := uint8(len(m.Players))
	for i := uint8(1); i <= n; i++ {
		s := (from + i) % n
		p := m.Players[s]
		if p != nil && !p.Folded && p.Chips > 0 {
			return s
		}
	}
	return 255
}

// nextEnvidoBettingActiveSeatAfter skips folded, envido-folded, AND 0-chip players.
// Use when advancing the actor inside EnvidoBetting.
func (m *Match) nextEnvidoBettingActiveSeatAfter(from uint8) uint8 {
	n := uint8(len(m.Players))
	for i := uint8(1); i <= n; i++ {
		s := (from + i) % n
		p := m.Players[s]
		if p != nil && !p.Folded && !p.EnvidoFolded && p.Chips > 0 {
			return s
		}
	}
	return 255
}

// activeSeatCount returns the number of non-folded players.
func (m *Match) activeSeatCount() int {
	count := 0
	for _, p := range m.Players {
		if p != nil && !p.Folded {
			count++
		}
	}
	return count
}

// envidoActiveSeatCount returns players still contesting the envido pot
// (neither truco-folded nor envido-folded).
func (m *Match) envidoActiveSeatCount() int {
	count := 0
	for _, p := range m.Players {
		if p != nil && !p.Folded && !p.EnvidoFolded {
			count++
		}
	}
	return count
}

// currentTrickIndex returns which trick index (0,1,2) corresponds to the current stage.
func (m *Match) currentTrickIndex() int {
	switch m.Stage {
	case Hand1:
		return 0
	case Hand2:
		return 1
	case Hand3:
		return 2
	default:
		return 0
	}
}

// transformCard applies UY suit promotion if a muestra is set.
func (m *Match) transformCard(c Card) Card {
	if m.Muestra == nil {
		return c
	}
	return UY(c, *m.Muestra)
}

// settle resolves the hand: awards pots, then either starts the next hand
// or ends the match. It is called from within the closing action's Apply.
func (m *Match) settle() []Event {
	var evs []Event

	// Build folded array for HandWinner.
	n := len(m.Players)
	folded := make([]bool, n)
	for i, p := range m.Players {
		if p == nil {
			folded[i] = true
		} else {
			folded[i] = p.Folded
		}
	}

	// Walkover: only one non-folded player — no tricks needed.
	// m.envidoWinnerSeat is intentionally NOT set here: a truco walkover means
	// nobody actively contested envido in a way that requires proof, so no reveal fires.
	var winners []uint8
	if m.activeSeatCount() == 1 {
		for i, pl := range m.Players {
			if pl != nil && !pl.Folded {
				// Award envido pot directly: awardEnvidoPot() requires a declared
				// score and falls back to BB, which may have folded. Winner takes all.
				if m.EnvidoPot > 0 {
					m.Players[i].Chips += m.EnvidoPot
					evs = append(evs, Event{Kind: EvPotAwarded, Seat: uint8(i), Amount: m.EnvidoPot, EnvidoCtx: true})
					m.EnvidoPot = 0
				}
				winners = []uint8{uint8(i)}
				break
			}
		}
	} else {
		winners = rules.HandWinner(m.Tricks, folded)
	}
	evs = append(evs, Event{Kind: EvHandWon, Winners: winners})

	// Reveal envido winner's hand if envido was played this hand.
	if m.envidoWinnerSeat != 255 && len(m.envidoWinnerHand) > 0 {
		evs = append(evs, Event{
			Kind:  EvEnvidoReveal,
			Seat:  m.envidoWinnerSeat,
			Cards: m.envidoWinnerHand,
		})
	}

	// Award main pot via side-pot tiers.
	evs = append(evs, m.awardMainPot(winners)...)

	// Award remaining envido pot to truco winner(s) if nobody declared envido.
	// After this, awardEnvidoPot() becomes a no-op (pot is 0). m.envidoWinnerSeat
	// is intentionally NOT set: nobody declared a score, so no reveal is owed.
	if m.EnvidoPot > 0 && len(winners) > 0 {
		share := m.EnvidoPot / len(winners)
		remainder := m.EnvidoPot % len(winners)
		for i, w := range winners {
			if m.Players[w] != nil {
				award := share
				if i == 0 {
					award += remainder
				}
				m.Players[w].Chips += award
				evs = append(evs, Event{Kind: EvPotAwarded, Seat: w, Amount: award})
			}
		}
		m.EnvidoPot = 0
	}

	// Award envido pot (handles declared envido; no-op if already awarded above).
	evs = append(evs, m.awardEnvidoPot()...)

	// Next hand or game over.
	evs = append(evs, m.advanceMatch()...)

	return evs
}

// awardMainPot distributes the main pot accounting for all-in side pots.
func (m *Match) awardMainPot(winners []uint8) []Event {
	if len(winners) == 0 || m.MainPot == 0 {
		return nil
	}

	// Collect unique commitment tiers in ascending order.
	tiers := make([]int, 0, len(m.Players))
	seen := make(map[int]bool)
	for _, p := range m.Players {
		if p != nil && !seen[p.CommittedThisHand] && p.CommittedThisHand > 0 {
			tiers = append(tiers, p.CommittedThisHand)
			seen[p.CommittedThisHand] = true
		}
	}
	sort.Ints(tiers)

	var evs []Event
	prev := 0
	for _, tier := range tiers {
		delta := tier - prev
		// How many players contributed to this tier?
		contributors := 0
		for _, p := range m.Players {
			if p != nil && p.CommittedThisHand >= tier {
				contributors++
			}
		}
		tierPot := delta * contributors

		// Eligible winners: overall winners who contributed at least this tier.
		eligible := make([]uint8, 0)
		for _, w := range winners {
			if int(m.Players[w].CommittedThisHand) >= tier {
				eligible = append(eligible, w)
			}
		}
		if len(eligible) == 0 {
			// Winners were all-in below this tier; find best non-folded player
			// who contributed to this tier and is not a winner.
			for i, p := range m.Players {
				if p != nil && !p.Folded && p.CommittedThisHand >= tier {
					eligible = append(eligible, uint8(i))
					break
				}
			}
		}

		// Final safety: if still no eligible (e.g. everyone else folded),
		// give to the hand winners anyway.
		if len(eligible) == 0 {
			eligible = winners
		}

		share := tierPot / len(eligible)
		remainder := tierPot % len(eligible)
		for i, w := range eligible {
			award := share
			if i == 0 {
				award += remainder
			}
			m.Players[w].Chips += award
			evs = append(evs, Event{Kind: EvPotAwarded, Seat: w, Amount: award})
		}
		prev = tier
	}
	m.MainPot = 0
	return evs
}

// openEnvido executes the shared chip-deduction and state-transition logic for a
// RaiseEnvido action. Guards (turn, window, stage, amount) are checked by the
// calling state before invoking this.
func (m *Match) openEnvido(a Action) ([]Event, error) {
	// Snapshot the current truco betting round before we overwrite it so that
	// ResumeFromEnvido can restore the exact state (CurrentBet, LastRaiserSeat,
	// and each player's BetThisRound) after the envido side pot is resolved.
	m.preEnvidoCurrentBet = m.CurrentBet
	m.preEnvidoLastRaiser = m.LastRaiserSeat
	m.preEnvidoBets = make([]int, len(m.Players))
	for i, pl := range m.Players {
		if pl != nil {
			m.preEnvidoBets[i] = pl.BetThisRound
		}
	}

	// Reset BetThisRound to each player's pre-paid envido blind so the envido
	// betting round tracks only envido contributions, not leftover truco blinds.
	for _, pl := range m.Players {
		if pl != nil {
			pl.BetThisRound = pl.EnvidoBlind
		}
	}
	p := m.Players[a.Seat]
	owed := max(a.Amount-p.BetThisRound, 0)
	if p.Chips < owed {
		return nil, fmt.Errorf("not enough chips")
	}
	p.Chips -= owed
	p.BetThisRound = a.Amount
	p.EnvidoCommitted += owed
	p.EnvidoActed = true
	m.EnvidoPot += owed
	m.CurrentBet = a.Amount
	m.LastRaiserSeat = a.Seat
	m.preEnvidoStateID = m.CState.StateID()
	m.preEnvidoStage = m.Stage
	m.preEnvidoActorSeat = m.ActorSeat

	m.ActorSeat = m.nextEnvidoBettingActiveSeatAfter(a.Seat)
	m.CState = &EnvidoBettingState{match: m, returnTo: m.preEnvidoStateID}
	m.StateID = StateEnvidoBetting

	return []Event{
		{Kind: EvEnvidoOpened, Seat: a.Seat, Amount: a.Amount, EnvidoCtx: true},
		{Kind: EvPhaseChanged, Stage: m.Stage},
	}, nil
}

// awardEnvidoPot awards the envido side pot to the highest non-folded declarer.
func (m *Match) awardEnvidoPot() []Event {
	if m.EnvidoPot == 0 {
		return nil
	}

	// Find best envido score among non-folded players with declared scores.
	// Iterate in SB-relative order so the first best score encountered wins ties.
	bestSeat := uint8(255)
	var bestScore EnvidoScore
	florWinner := uint8(255)
	declarerCount := 0 // how many seats had eligible declared scores

	_, sbSeat := m.sbSeatOnly()
	n := uint8(len(m.Players))
	for i := uint8(0); i < n; i++ {
		seat := (sbSeat + i) % n
		score := m.EnvidoScores[seat]
		p := m.Players[seat]
		if p == nil || p.Folded || p.EnvidoFolded || !score.IsDeclared() || score.IsSonBuenas() {
			continue
		}
		declarerCount++
		// Flor beats all normal scores.
		if score.IsFlor() {
			if florWinner == 255 {
				florWinner = seat
				bestSeat = seat
				bestScore = score
			} else {
				// Compare flor scores; first encountered wins ties (SB-relative).
				if score.Points() > bestScore.Points() {
					bestSeat = seat
					bestScore = score
				}
			}
			continue
		}
		if florWinner != 255 {
			continue // flor beats any normal envido
		}
		// First encountered wins ties (SB-relative).
		if bestSeat == 255 || score.Points() > bestScore.Points() {
			bestSeat = seat
			bestScore = score
		}
	}

	if bestSeat == 255 {
		// Nobody raised envido — refund the blind to BB using frozen hand seat.
		bbSeat := m.handBBSeat
		if m.Players[bbSeat] != nil && m.EnvidoPot > 0 {
			m.Players[bbSeat].Chips += m.EnvidoPot
			ev := Event{Kind: EvPotAwarded, Seat: bbSeat, Amount: m.EnvidoPot, EnvidoCtx: true}
			m.EnvidoPot = 0
			return []Event{ev}
		}
		return nil
	}

	p := m.Players[bestSeat]
	p.Chips += m.EnvidoPot
	ev := Event{Kind: EvPotAwarded, Seat: bestSeat, Amount: m.EnvidoPot, EnvidoCtx: true}
	m.EnvidoPot = 0

	// Only stage a reveal when the win was actively contested — i.e. at least two
	// players had declared scores compared. A single declarer is a walkover: no
	// score was disputed, so there is nothing to prove (rules.md L209).
	if declarerCount >= 2 {
		m.envidoWinnerSeat = bestSeat
		hand := make([]Card, 0, len(p.Played)+len(p.Hand))
		hand = append(hand, p.Played...)
		hand = append(hand, p.Hand...)
		m.envidoWinnerHand = hand
	}

	return []Event{ev}
}

// advanceMatch signals the hand is settled; the room schedules the next hand.
func (m *Match) advanceMatch() []Event {
	// Remove broke players and count survivors in one pass.
	var evs []Event
	solvent := 0
	for i, p := range m.Players {
		if p == nil {
			continue
		}
		if p.Chips == 0 {
			m.Players[i] = nil
			evs = append(evs, Event{Kind: EvPlayerEliminated, Seat: uint8(i)})
		} else {
			solvent++
		}
	}

	if solvent >= 2 {
		m.Stage = Settled
		return append(evs, Event{Kind: EvSettled})
	}

	// One player has all chips: game over.
	var winner uint8 = 255
	for _, p := range m.Players {
		if p != nil {
			winner = p.Seat
			break
		}
	}
	m.CState = &EndState{match: m}
	m.StateID = StateEnd
	m.Stage = Settled
	return append(evs, Event{Kind: EvGameOver, Seat: winner})
}
