package game

import (
	"fmt"
	"math/rand/v2"
	"time"
)

// BettingRoundSnapshot captures everything needed to resume a betting round
// after it has been suspended by a nested side-game (envido today; in the UY
// variant, more orbits may nest). Bundled into one struct so additional nested
// suspensions cost one field, not six.
type BettingRoundSnapshot struct {
	StateID    StateID
	Stage      Stage
	ActorSeat  OptSeat
	CurrentBet int
	LastRaiser OptSeat
	BetsBySeat []int // per-seat BetThisRound, indexed by Players slice
}

// MaxPlayers is the most seats a room can have.
const MaxPlayers = 10

// Match is the complete game state. It is a fold over its events: rules read it
// and emit events, and only Match.on changes it. Deadline and Timeouts are the
// exception, since a restart gives players their time again.
type Match struct {
	ID      string
	Players []*PlayerState // length 2..MaxPlayers; all seats filled at match start
	Dealer  Seat           // rotates anticlockwise each hand
	SB, BB  int            // blind sizes

	StartSB, StartBB int // blind sizes at the start of a match; Restart goes back to them

	BlindRaiseEvery time.Duration // time between doublings of the blinds; 0 = never
	NextBlindRaise  time.Time     // zero until the first hand with raises on

	Muestra *Card // nil until revealed; always nil without muestra (AR rules)

	MainPot   int
	EnvidoPot int

	Stage     Stage
	ActorSeat OptSeat // nobody acts between hands

	CurrentBet     int
	OpenRaiserSeat OptSeat // seat that interrupted card play with Raise; for resuming action
	LastRaiserSeat OptSeat // last player to Raise (envido or truco); for closing betting round

	envidoPhase EnvidoPhase

	Tricks       [3]TrickResult
	TrickBest    [3][]Seat     // seats that hold each played trick; several = parda. See markTricks
	EnvidoScores []EnvidoScore // len == len(Players)

	unsaved []Event // domain events since the last TakeUnsaved

	CState  State   // runtime FSM state
	StateID StateID // serialisable mirror of CState.StateID()

	Deadline time.Time
	Timeouts map[StateID]time.Duration

	// SB/BB seats frozen at StartHand; stable for the whole hand even if new
	// players sit mid-hand (which would shift the live BlindSeats() result).
	handSBSeat OptSeat
	handBBSeat OptSeat

	// saved when entering EnvidoBetting; restored on resolution
	preEnvidoSnapshot BettingRoundSnapshot

	envidoWinnerSeat OptSeat // winner of a contested envido

	Winner OptSeat // seat that won the match, once it ends

	NoFlor        bool // three cards of a suit score as plain envido; set before the first hand
	withMuestra   bool
	hiddenMuestra *Card // dealt but not revealed; never projected
	rng           *rand.Rand
	DefaultStack  int // starting chip count assigned to players when they sit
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
		Players:      players,
		SB:           sb,
		BB:           bb,
		StartSB:      sb,
		StartBB:      bb,
		DefaultStack: defaultStack,
		withMuestra:  withMuestra,
		rng:          rng,
		Dealer:       0,
		Timeouts: map[StateID]time.Duration{
			StatePlaying:           30 * time.Second,
			StatePreFlopBlind:      30 * time.Second,
			StateMidHandTrucoRaise: 30 * time.Second,
			StateEnvidoBetting:     30 * time.Second,
			StateEnvidoReveal:      5 * time.Second,
		},
	}
	m.resetEnvidoScores()
	m.setState(StateWaiting)
	return m
}

// WithMuestra reports whether the match plays with a muestra (UY rules).
func (m *Match) WithMuestra() bool { return m.withMuestra }

// HandSBSeat returns the frozen small blind seat for this hand.
func (m *Match) HandSBSeat() OptSeat { return m.handSBSeat }

// HandBBSeat returns the frozen big blind seat for this hand.
func (m *Match) HandBBSeat() OptSeat { return m.handBBSeat }

// playerAt returns the player in the seat, or nil.
func (m *Match) playerAt(seat OptSeat) *PlayerState {
	if !seat.OK || int(seat.Seat) >= len(m.Players) {
		return nil
	}
	return m.Players[seat.Seat]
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
func (m *Match) getPlayerFullHand(seat Seat) []Card {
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
	m.LastRaiserSeat = NoSeat
}

// Apply plays an action. It delegates to the current FSM state.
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
	if m.SeatOf(a.PlayerID).OK {
		return nil, fmt.Errorf("ya estás sentado")
	}

	evs := []Event{m.emit(Event{Kind: EvPlayerSat, Seat: At(a.Seat), PlayerID: a.PlayerID, Name: a.PlayerName, Amount: m.DefaultStack})}

	if m.seatedCount() >= 2 && m.StateID == StateWaiting {
		evs = append(evs, m.StartHand()...)
	}

	return evs, nil
}

// Restart clears a finished match, so players can sit for a new one with full
// stacks and the first blinds. It reports false when there is nothing to restart.
func (m *Match) Restart() bool {
	if m.StateID != StateEnd {
		return false
	}
	m.emit(Event{Kind: EvTableCleared})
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
	m.ActorSeat = NoSeat
	m.Winner = NoSeat
	m.handSBSeat, m.handBBSeat = NoSeat, NoSeat
	m.Stage = PreFlop
	m.setState(StateWaiting)
}

// Leave takes a player out of the match, chips included. During a hand the seat
// stays until the hand ends, since its bets are in the pot; CheckTimers folds it.
func (m *Match) Leave(playerID string) []Event {
	seat := m.SeatOf(playerID)
	if !seat.OK {
		return nil
	}
	return []Event{m.emit(Event{Kind: EvPlayerLeft, Seat: seat})}
}

// Back marks a player as present again. It reports whether they were away.
func (m *Match) Back(playerID string) bool {
	seat := m.SeatOf(playerID)
	if !seat.OK {
		return false
	}
	p := m.playerAt(seat)
	was := p.Away()
	if p.Timeouts > 0 {
		m.emit(Event{Kind: EvPlayerBack, Seat: seat})
	}
	return was
}

// endMatch declares the last player with chips the winner. If everyone left,
// the table waits for new players instead.
func (m *Match) endMatch() []Event {
	winner := NoSeat
	for _, p := range m.Players {
		if p != nil && !p.Left && p.Chips > 0 {
			winner = At(p.Seat)
		}
	}
	if !winner.OK {
		m.emit(Event{Kind: EvTableCleared})
		return nil
	}
	m.moveTo(StateEnd, Settled, NoSeat)
	return []Event{m.emit(Event{Kind: EvGameOver, Seat: winner})}
}

// SeatOf returns the seat index for playerID, or NoSeat. Players who left do not count.
func (m *Match) SeatOf(playerID string) OptSeat {
	for _, p := range m.Players {
		if p != nil && p.ID == playerID && !p.Left {
			return At(p.Seat)
		}
	}
	return NoSeat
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
				m.emit(Event{Kind: EvSeatFreed, Seat: At(Seat(i))})
			}
		}
		if m.seatedCount() < 2 {
			return m.endMatch()
		}
	}
	if m.seatedCount() < 2 {
		return nil
	}

	nextRaise, blindsRaised := m.blindsClock()
	// The dealer rotates anticlockwise to the next occupied seat.
	evs := []Event{
		m.emit(Event{Kind: EvNewHandStarted, Seat: At(m.nextOccupiedSeatAfter(m.Dealer)), NextRaise: nextRaise}),
		m.emit(m.deal()),
	}
	if blindsRaised {
		evs = append(evs, m.emit(Event{Kind: EvBlindsRaised, Amount: m.BB * 2}))
	}
	evs = append(evs,
		m.postBlind(m.handSBSeat.Seat, m.SB, false),
		m.postBlind(m.handBBSeat.Seat, m.BB, false), // Main blind
		m.postBlind(m.handBBSeat.Seat, m.BB, true),  // Envido blind
	)

	// Pre-flop first actor: seat after BB (anticlockwise = +1).
	// Skip players the blinds put all-in: they have no actions and would stall the turn.
	m.moveTo(StatePreFlopBlind, PreFlop, m.nextBettingActiveSeatAfter(m.handBBSeat.Seat))
	if !m.ActorSeat.OK {
		// Nobody has chips left to bet: go straight to the cards.
		evs = append(evs, (&PreFlopBlindState{match: m}).close(m)...)
	}
	m.resetDeadline()
	return evs
}

// deal shuffles and gives three cards to each player.
func (m *Match) deal() Event {
	result := Deal(Shuffle(NewDeck(), m.rng), m.seatedCount(), m.withMuestra)
	ev := Event{Kind: EvDealt, Card: result.Muestra, Hands: make([][]Card, len(m.Players))}
	next := 0
	for i, p := range m.Players {
		if p != nil {
			ev.Hands[i] = result.Hands[next]
			next++
		}
	}
	return ev
}

// blindsClock returns when the blinds go up next, and whether they go up now.
// It runs only between hands. The clock starts on the first hand, not while the
// room waits.
func (m *Match) blindsClock() (next time.Time, raise bool) {
	now := time.Now()
	if m.BlindRaiseEvery == 0 || now.Before(m.NextBlindRaise) {
		return m.NextBlindRaise, false
	}
	chips := 0
	for _, p := range m.Players {
		if p != nil {
			chips += p.Chips
		}
	}
	// A blind over all the chips in play means nothing, and would grow forever.
	raise = !m.NextBlindRaise.IsZero() && m.BB*2 <= chips
	return now.Add(m.BlindRaiseEvery), raise
}

// postBlind deducts chips and records the blind commitment.
// The envido blind does not count toward BetThisRound (which tracks the truco
// betting round); only the main blind sets the call floor for truco.
func (m *Match) postBlind(seat Seat, amount int, isEnvido bool) Event {
	actual := min(m.Players[seat].Chips, amount) // all-in blind
	return m.emit(Event{Kind: EvBlindsPosted, Seat: At(seat), Amount: actual, EnvidoCtx: isEnvido})
}

// BlindSeats returns (SB seat, BB seat) for the current dealer position.
// It skips empty chairs.
func (m *Match) BlindSeats() (sb, bb Seat) {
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

func (m *Match) nextOccupiedSeatAfter(from Seat) Seat {
	n := Seat(len(m.Players))
	for i := Seat(1); i <= n; i++ {
		s := (from + i) % n
		if m.Players[s] != nil {
			return s
		}
	}
	return from // Should not happen if seatedCount >= 1
}

// nextActiveSeatAfter returns the next seated player who hasn't folded (truco fold).
func (m *Match) nextActiveSeatAfter(from Seat) OptSeat {
	n := Seat(len(m.Players))
	for i := Seat(1); i <= n; i++ {
		s := (from + i) % n
		if m.Players[s] != nil && !m.Players[s].Folded {
			return At(s)
		}
	}
	return NoSeat
}

// othersCanBet reports whether a non-folded player other than seat still has
// chips. A raise nobody can answer opens an orbit with no actor.
func (m *Match) othersCanBet(seat Seat) bool {
	for i, p := range m.Players {
		if Seat(i) != seat && p != nil && !p.Folded && p.Chips > 0 {
			return true
		}
	}
	return false
}

// canOpenEnvido reports whether seat may open the envido side pot now.
func (m *Match) canOpenEnvido(seat Seat) bool {
	p := m.Players[seat]
	return m.EnvidoPhase() == EnvidoAvailable && p.Chips+p.EnvidoBlind >= m.BB && m.othersCanBet(seat)
}

// nextBettingActiveSeatAfter skips folded AND 0-chip players.
// Use when advancing the actor inside TrucoBetting so broke all-ins are bypassed.
func (m *Match) nextBettingActiveSeatAfter(from Seat) OptSeat {
	n := Seat(len(m.Players))
	for i := Seat(1); i <= n; i++ {
		s := (from + i) % n
		p := m.Players[s]
		if p != nil && !p.Folded && p.Chips > 0 {
			return At(s)
		}
	}
	return NoSeat
}

// nextEnvidoBettingActiveSeatAfter skips envido-folded AND 0-chip players.
// Use when advancing the actor inside EnvidoBetting.
func (m *Match) nextEnvidoBettingActiveSeatAfter(from Seat) OptSeat {
	n := Seat(len(m.Players))
	for i := Seat(1); i <= n; i++ {
		s := (from + i) % n
		p := m.Players[s]
		if p != nil && !p.EnvidoFolded && p.Chips > 0 {
			return At(s)
		}
	}
	return NoSeat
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

// openEnvido executes the shared logic for a
// RaiseEnvido action. Guards (turn, window, stage, amount) are checked by the
// calling state before invoking this.
func (m *Match) openEnvido(a Action) ([]Event, error) {
	p := m.Players[a.Seat]
	owed := max(a.Amount-p.EnvidoBlind, 0)
	if p.Chips < owed {
		return nil, fmt.Errorf("no te alcanzan las fichas")
	}

	ev := m.emit(Event{Kind: EvEnvidoOpened, Seat: At(a.Seat), Amount: a.Amount, EnvidoCtx: true})
	m.moveTo(StateEnvidoBetting, m.Stage, m.nextEnvidoBettingActiveSeatAfter(a.Seat))
	return []Event{ev, {Kind: EvPhaseChanged, Stage: m.Stage}}, nil
}
