package game

import (
	"fmt"
	"math/rand/v2"
	"time"
	"trucker/internal/game/rules"
)

// EnvidoPhase tracks where the envido side-pot is in its lifecycle this hand.
type EnvidoPhase uint8

const (
	EnvidoAvailable EnvidoPhase = iota // can still be opened
	EnvidoOpen                         // betting in progress
	EnvidoCarried                      // bets settled, waiting for the muestra to play the last round
	EnvidoDone                         // resolved (scored, walked over, or window closed)
)

// EnvidoPhase returns the current envido lifecycle state.
func (m *Match) EnvidoPhase() EnvidoPhase { return m.envidoPhase }

// BettingRoundSnapshot captures everything needed to resume a betting round
// after it has been suspended by a nested side-game (envido today; in the UY
// variant, more orbits may nest). Bundled into one struct so additional nested
// suspensions cost one field, not six.
type BettingRoundSnapshot struct {
	StateID    StateID
	Stage      Stage
	ActorSeat  uint8
	CurrentBet int
	LastRaiser uint8
	BetsBySeat []int // per-seat BetThisRound, indexed by Players slice
}

// MaxPlayers is the most seats a room can have.
const MaxPlayers = 10

// Match is the complete, authoritative game state. It is mutated only by Apply.
type Match struct {
	ID      string
	Players []*PlayerState // length 2..MaxPlayers; all seats filled at match start
	Dealer  uint8          // rotates anticlockwise each hand
	SB, BB  int            // blind sizes

	StartSB, StartBB int // blind sizes at the start of a match; Restart goes back to them

	BlindRaiseEvery time.Duration // time between doublings of the blinds; 0 = never
	NextBlindRaise  time.Time     // zero until the first hand with raises on

	Muestra *Card // nil until revealed; always nil without muestra (AR rules)

	MainPot   int
	EnvidoPot int

	Stage     Stage
	ActorSeat uint8

	CurrentBet     int
	OpenRaiserSeat uint8 // seat that interrupted card play with Raise; 255 = none; for resuming action
	LastRaiserSeat uint8 // last player to Raise; 255 = none/unopened (envido or truco); for closing betting round

	envidoPhase EnvidoPhase

	Tricks       [3]TrickResult
	TrickBest    [3][]uint8 // seats that hold each played trick; several = parda. See markTricks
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
	preEnvidoSnapshot BettingRoundSnapshot

	// envido winner tracking (set when awardEnvidoPot resolves the pot)
	envidoWinnerSeat  uint8
	envidoWinnerScore EnvidoScore

	Winner uint8 // seat that won the match; 255 until it ends

	NoFlor        bool // three cards of a suit score as plain envido; set before the first hand
	withMuestra   bool
	hiddenMuestra *Card // dealt but not revealed; never projected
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
		Winner:         255,
		StartSB:        sb,
		StartBB:        bb,
		DefaultStack:   defaultStack,
		withMuestra:    withMuestra,
		rng:            rng,
		Dealer:         0,
		LastRaiserSeat: 255,
		OpenRaiserSeat: 255,
		ActorSeat:      255,
		Timeouts: map[StateID]time.Duration{
			StatePlaying:           30 * time.Second,
			StatePreFlopBlind:      30 * time.Second,
			StateMidHandTrucoRaise: 30 * time.Second,
			StateEnvidoBetting:     30 * time.Second,
			StateEnvidoReveal:      5 * time.Second,
		},
	}
	m.resetEnvidoScores()
	m.bindStates()
	return m
}

// WithMuestra reports whether the match plays with a muestra (UY rules).
func (m *Match) WithMuestra() bool { return m.withMuestra }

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

// TickEnvidoReveal is called periodically. If the match is in EnvidoReveal and the
// deadline has passed, it calls ResumeFromEnvido and returns the resulting events.
func (m *Match) TickEnvidoReveal() ([]Event, bool) {
	// settle leaves StateID as is, so a hand that ended on the reveal must not resume again.
	if m.StateID != StateEnvidoReveal || m.Stage == Settled {
		return nil, false
	}
	if time.Now().Before(m.Deadline) {
		return nil, false
	}
	return m.ResumeFromEnvido(), true
}

// CheckTimers is called periodically. It dispatches an auto-action for the current
// actor if the deadline has passed, or at once if the actor is away or left.
func (m *Match) CheckTimers() []Event {
	if m.Deadline.IsZero() || m.StateID == StateWaiting || m.Stage == Settled || m.ActorSeat == 255 {
		return nil
	}

	p := m.Players[m.ActorSeat]
	if p == nil {
		return nil
	}
	gone := p.Left || p.Away()
	if !gone {
		if time.Now().Before(m.Deadline) {
			return nil
		}
		p.Timeouts++
	}

	var a Action
	a.Seat = m.ActorSeat

	switch {
	case p.Left && m.StateID != StateEnvidoBetting:
		a.Kind = Fold

	case m.StateID == StatePlaying:
		// Auto-play lowest card.
		card := m.lowestCardInHand(m.ActorSeat)
		if card == nil {
			// Should not happen if it's their turn in Playing.
			return nil
		}
		a.Kind = PlayCard
		a.Card = card

	case IsTrucoBetting(m) || m.StateID == StateEnvidoBetting:
		// Auto-fold if they owe chips, else auto-check.
		if m.CurrentBet > p.BetThisRound {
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

	if gone {
		return evs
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
		if rules.Beats(m.transformCard(lowest), m.transformCard(p.Hand[i])) {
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
		}
	}
	m.CurrentBet = 0
	m.LastRaiserSeat = 255
}

func (m *Match) bindStates() {
	m.CState = &WaitingState{match: m}
	m.StateID = StateWaiting
}

// Apply is the single mutator of Match. It delegates to the current FSM state.
func (m *Match) Apply(a Action) ([]Event, error) {
	// Mid-hand joins bypass the FSM: the hand is already running, so we just
	// seat the player without starting a new one.
	if a.Kind == Sit && m.StateID != StateWaiting {
		return m.applySit(a)
	}

	if m.StateID != StateWaiting && m.Stage == Settled {
		return nil, fmt.Errorf("la ronda ya terminó")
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

func (m *Match) applySit(a Action) ([]Event, error) {
	if m.StateID == StateEnd {
		return nil, fmt.Errorf("la partida terminó")
	}
	if int(a.Seat) >= len(m.Players) {
		return nil, fmt.Errorf("asiento inválido")
	}
	if m.Players[a.Seat] != nil {
		return nil, fmt.Errorf("el asiento está ocupado")
	}
	if m.SeatOf(a.PlayerID) != 255 {
		return nil, fmt.Errorf("ya estás sentado")
	}

	m.seatPlayer(a.Seat, a.PlayerID, a.PlayerName)

	evs := []Event{{Kind: EvPlayerSat, Seat: uint8(a.Seat)}}

	if m.seatedCount() >= 2 && m.StateID == StateWaiting {
		evs = append(evs, m.StartHand()...)
	}

	return evs, nil
}

func (m *Match) seatPlayer(seat uint8, id, name string) {
	m.Players[seat] = &PlayerState{
		ID:           id,
		Name:         name,
		Seat:         seat,
		Chips:        m.DefaultStack,
		Folded:       true, // Folded until next hand
		EnvidoFolded: true,
	}
}

// Restart clears a finished match, so players can sit for a new one with full
// stacks and the first blinds. It reports false when there is nothing to restart.
func (m *Match) Restart() bool {
	if m.StateID != StateEnd {
		return false
	}
	m.reset()
	return true
}

// reset empties the table and waits for players.
func (m *Match) reset() {
	clear(m.Players)
	m.SB, m.BB = m.StartSB, m.StartBB
	m.NextBlindRaise = time.Time{}
	m.Muestra = nil
	m.envidoPhase = EnvidoAvailable
	m.CurrentBet = 0
	m.ActorSeat = 255
	m.Winner = 255
	m.handSBSeat, m.handBBSeat = 255, 255
	m.Stage = PreFlop
	m.bindStates()
}

// Leave takes a player out of the match, chips included. During a hand the seat
// stays until the hand ends, since its bets are in the pot; CheckTimers folds it.
func (m *Match) Leave(playerID string) []Event {
	seat := m.SeatOf(playerID)
	if seat == 255 {
		return nil
	}
	m.Players[seat].Left = true
	if m.StateID == StateWaiting {
		m.Players[seat] = nil
	}
	return []Event{{Kind: EvPlayerLeft, Seat: seat}}
}

// Back marks a player as present again. It reports whether they were away.
func (m *Match) Back(playerID string) bool {
	seat := m.SeatOf(playerID)
	if seat == 255 {
		return false
	}
	p := m.Players[seat]
	was := p.Away()
	p.Timeouts = 0
	return was
}

// endMatch declares the last player with chips the winner. If everyone left,
// the table waits for new players instead.
func (m *Match) endMatch() []Event {
	m.Winner = 255
	for _, p := range m.Players {
		if p != nil && !p.Left && p.Chips > 0 {
			m.Winner = p.Seat
		}
	}
	if m.Winner == 255 {
		m.reset()
		return nil
	}
	m.CState = &EndState{match: m}
	m.StateID = StateEnd
	m.Stage = Settled
	return []Event{{Kind: EvGameOver, Seat: m.Winner}}
}

// SeatOf returns the seat index for playerID, or 255 if not seated. Players who left do not count.
func (m *Match) SeatOf(playerID string) uint8 {
	for _, p := range m.Players {
		if p != nil && p.ID == playerID && !p.Left {
			return p.Seat
		}
	}
	return 255
}

// StartHand resets per-hand state, deals, posts blinds, and enters TrucoBetting.
// Returns the events that should be broadcast for this hand start.
func (m *Match) StartHand() []Event {
	if m.StateID == StateEnd {
		return nil
	}
	if m.Stage == Settled {
		// The last hand's broke and gone players kept their seats to show their cards.
		for i, p := range m.Players {
			if p != nil && (p.Left || p.Chips == 0) {
				m.Players[i] = nil
			}
		}
		if m.seatedCount() < 2 {
			return m.endMatch()
		}
	}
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
		p.BetThisRound = 0
		p.EnvidoBlind = 0
		p.CommittedThisHand = 0
	}

	// Reset match state.
	m.MainPot = 0
	m.EnvidoPot = 0
	m.Tricks = [3]TrickResult{}
	m.TrickBest = [3][]uint8{}
	m.resetEnvidoScores()
	m.envidoPhase = EnvidoAvailable
	m.CurrentBet = 0
	m.LastRaiserSeat = 255
	m.OpenRaiserSeat = 255
	m.handSBSeat = 255
	m.handBBSeat = 255
	m.preEnvidoSnapshot = BettingRoundSnapshot{ActorSeat: 255, LastRaiser: 255}
	m.envidoWinnerSeat = 255
	m.envidoWinnerScore = EnvidoUndeclared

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
	m.Muestra = nil
	m.hiddenMuestra = result.Muestra

	blindsRaised := m.raiseBlinds()

	// Determine blind seats and freeze them for the duration of this hand.
	// BlindSeats() uses seatedCount(), which changes as bots join mid-hand;
	// storing the seats here prevents the close condition from drifting.
	sbSeat, bbSeat := m.BlindSeats()
	m.handSBSeat = sbSeat
	m.handBBSeat = bbSeat

	// Post blinds.
	blinds := []Event{
		m.postBlind(sbSeat, m.SB, false),
		m.postBlind(bbSeat, m.BB, false), // Main blind
		m.postBlind(bbSeat, m.BB, true),  // Envido blind
	}

	// Pre-flop first actor: seat after BB (anticlockwise = +1).
	m.Stage = PreFlop
	m.CurrentBet = m.BB
	// No voluntary raise yet — LastRaiserSeat and OpenRaiserSeat stays 255. The round closes when
	// the BB acts (without raising), or when a voluntary raise occurs and the
	// orbit returns to the raiser.
	m.OpenRaiserSeat = 255
	m.LastRaiserSeat = 255
	// Skip players the blinds put all-in: they have no actions and would stall the turn.
	m.ActorSeat = m.nextBettingActiveSeatAfter(bbSeat)

	// Enter pre-flop blind round.
	pf := &PreFlopBlindState{match: m}
	m.CState = pf
	m.StateID = StatePreFlopBlind

	evs := []Event{
		{Kind: EvNewHandStarted},
		{Kind: EvDealt},
	}
	if blindsRaised {
		evs = append(evs, Event{Kind: EvBlindsRaised, Amount: m.BB})
	}
	evs = append(evs, blinds...)
	if m.ActorSeat == 255 {
		// Nobody has chips left to bet: go straight to the cards.
		evs = append(evs, pf.close(m)...)
	}
	m.resetDeadline()
	return evs
}

// raiseBlinds doubles the blinds when their time is up. It runs only between
// hands. The clock starts on the first hand, not while the room waits.
func (m *Match) raiseBlinds() bool {
	now := time.Now()
	if m.BlindRaiseEvery == 0 || now.Before(m.NextBlindRaise) {
		return false
	}
	first := m.NextBlindRaise.IsZero()
	m.NextBlindRaise = now.Add(m.BlindRaiseEvery)
	chips := 0
	for _, p := range m.Players {
		if p != nil {
			chips += p.Chips
		}
	}
	// A blind over all the chips in play means nothing, and would grow forever.
	if first || m.BB*2 > chips {
		return false
	}
	m.SB *= 2
	m.BB *= 2
	return true
}

// postBlind deducts chips and records the blind commitment.
// The envido blind does not count toward BetThisRound (which tracks the truco
// betting round); only the main blind sets the call floor for truco.
func (m *Match) postBlind(seat uint8, amount int, isEnvido bool) Event {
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
	}
	return Event{Kind: EvBlindsPosted, Seat: seat, Amount: actual, EnvidoCtx: isEnvido}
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

// othersCanBet reports whether a non-folded player other than seat still has
// chips. A raise nobody can answer opens an orbit with no actor.
func (m *Match) othersCanBet(seat int) bool {
	for i, p := range m.Players {
		if i != seat && p != nil && !p.Folded && p.Chips > 0 {
			return true
		}
	}
	return false
}

// canOpenEnvido reports whether seat may open the envido side pot now.
func (m *Match) canOpenEnvido(seat int) bool {
	p := m.Players[seat]
	return m.EnvidoPhase() == EnvidoAvailable && p.Chips+p.EnvidoBlind >= m.BB && m.othersCanBet(seat)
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

// nextEnvidoBettingActiveSeatAfter skips envido-folded AND 0-chip players.
// Use when advancing the actor inside EnvidoBetting.
func (m *Match) nextEnvidoBettingActiveSeatAfter(from uint8) uint8 {
	n := uint8(len(m.Players))
	for i := uint8(1); i <= n; i++ {
		s := (from + i) % n
		p := m.Players[s]
		if p != nil && !p.EnvidoFolded && p.Chips > 0 {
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

// envidoActiveSeatCount returns players still contesting the envido pot.
func (m *Match) envidoActiveSeatCount() int {
	count := 0
	for _, p := range m.Players {
		if p != nil && !p.EnvidoFolded {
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

// foldTruco takes p out of truco. They leave envido too, unless they are in a
// pot that waits for the muestra.
func (m *Match) foldTruco(p *PlayerState) {
	p.Folded = true
	if m.envidoPhase != EnvidoCarried {
		p.EnvidoFolded = true
	}
	m.markTricks()
}

// transformCard applies UY suit promotion if a muestra is set.
func (m *Match) transformCard(c Card) Card {
	if m.Muestra == nil {
		return c
	}
	return UY(c, *m.Muestra)
}

// saveBettingRound records the current round so ResumeFromEnvido can return to it.
func (m *Match) saveBettingRound() {
	bets := make([]int, len(m.Players))
	for i, pl := range m.Players {
		if pl != nil {
			bets[i] = pl.BetThisRound
		}
	}
	m.preEnvidoSnapshot = BettingRoundSnapshot{
		StateID:    m.CState.StateID(),
		Stage:      m.Stage,
		ActorSeat:  m.ActorSeat,
		CurrentBet: m.CurrentBet,
		LastRaiser: m.LastRaiserSeat,
		BetsBySeat: bets,
	}
}

// openEnvido executes the shared chip-deduction and state-transition logic for a
// RaiseEnvido action. Guards (turn, window, stage, amount) are checked by the
// calling state before invoking this.
func (m *Match) openEnvido(a Action) ([]Event, error) {
	p := m.Players[a.Seat]
	owed := max(a.Amount-p.EnvidoBlind, 0)
	if p.Chips < owed {
		return nil, fmt.Errorf("no te alcanzan las fichas")
	}

	// Snapshot the current truco betting round before we overwrite it so that
	// ResumeFromEnvido can restore the exact state (CurrentBet, LastRaiserSeat,
	// and each player's BetThisRound) after the envido side pot is resolved.
	m.saveBettingRound()

	// Reset BetThisRound to each player's pre-paid envido blind so the envido
	// betting round tracks only envido contributions, not leftover truco blinds.
	for _, pl := range m.Players {
		if pl != nil {
			pl.BetThisRound = pl.EnvidoBlind
		}
	}
	p.Chips -= owed
	p.BetThisRound = a.Amount
	p.EnvidoCommitted += owed
	p.EnvidoActed = true
	m.EnvidoPot += owed
	m.CurrentBet = a.Amount
	m.LastRaiserSeat = a.Seat

	m.envidoPhase = EnvidoOpen
	m.ActorSeat = m.nextEnvidoBettingActiveSeatAfter(a.Seat)
	m.CState = &EnvidoBettingState{match: m, returnTo: m.preEnvidoSnapshot.StateID}
	m.StateID = StateEnvidoBetting

	return []Event{
		{Kind: EvEnvidoOpened, Seat: a.Seat, Amount: a.Amount, EnvidoCtx: true},
		{Kind: EvPhaseChanged, Stage: m.Stage},
	}, nil
}

