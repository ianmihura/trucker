package game

import (
	"fmt"
	"slices"
	"time"

	"trucker/internal/game/rules"
)

// Settings are the table rules an admin can change.
type Settings struct {
	Seats           int           `json:"seats"`
	SB              int           `json:"sb"`
	BB              int           `json:"bb"`
	Stack           int           `json:"stack"`
	BlindRaiseEvery time.Duration `json:"blind_raise_every"` // nanoseconds; 0 = never
	WithMuestra     bool          `json:"with_muestra"`
	NoFlor          bool          `json:"no_flor"`
}

// Configure changes the settings. Blinds apply from the next hand; the stack
// applies to players who sit later.
func (m *Match) Configure(s Settings) error {
	if s.Seats != len(m.Players) {
		// Per-seat slices are sized at hand start, so resizing mid-hand would break them.
		if m.StateID != StateWaiting {
			return fmt.Errorf("los asientos solo se pueden cambiar mientras la sala espera jugadores")
		}
		for i := s.Seats; i < len(m.Players); i++ {
			if m.Players[i] != nil {
				return fmt.Errorf("el asiento %d está ocupado", i+1)
			}
		}
	}
	m.emit(Event{Kind: EvConfigured, Seat: 255, Settings: &s})
	return nil
}

// FromLog rebuilds a match from its log. The player to act gets a full turn.
func FromLog(events []Event) (m *Match, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("broken event log: %v", r)
		}
	}()
	m = NewMatch(nil, 0, 0, 0, false, nil)
	for _, e := range events {
		m.on(e)
	}
	m.resetDeadline()
	return m, nil
}

// TakeUnsaved returns the domain events since the last call.
func (m *Match) TakeUnsaved() []Event {
	evs := m.unsaved
	m.unsaved = nil
	return evs
}

// emit applies the event to the match and adds it to the log.
func (m *Match) emit(e Event) Event {
	m.on(e)
	m.unsaved = append(m.unsaved, e)
	return e
}

// moveTo changes the state, the stage and the actor.
func (m *Match) moveTo(state StateID, stage Stage, actor uint8) {
	if state != m.CState.StateID() || stage != m.Stage || actor != m.ActorSeat {
		m.emit(Event{Kind: EvMoved, Seat: actor, State: state, Stage: stage})
	}
}

func (m *Match) setActor(seat uint8) { m.moveTo(m.CState.StateID(), m.Stage, seat) }

func (m *Match) setState(id StateID) {
	m.StateID = id
	switch id {
	case StateWaiting:
		m.CState = &WaitingState{match: m}
	case StatePreFlopBlind:
		m.CState = &PreFlopBlindState{match: m}
	case StatePlaying:
		m.CState = &PlayingState{match: m}
	case StateMidHandTrucoRaise:
		m.CState = &MidHandTrucoRaiseState{match: m}
	case StateEnvidoBetting:
		m.CState = &EnvidoBettingState{match: m}
	case StateEnvidoReveal:
		m.CState = &EnvidoRevealState{match: m}
	case StateEnd:
		m.CState = &EndState{match: m}
	default:
		panic(fmt.Sprintf("no such state: %d", id))
	}
}

// on is the only place that changes a match. It must depend on nothing but the
// match and the event: no clock, no random numbers. Stored logs go through it
// again after every restart, so a change here must still fold old events.
func (m *Match) on(e Event) {
	var p *PlayerState
	if int(e.Seat) < len(m.Players) {
		p = m.Players[e.Seat]
	}

	switch e.Kind {
	case EvConfigured:
		m.configure(*e.Settings)
	case EvPlayerSat:
		m.Players[e.Seat] = &PlayerState{
			ID:           e.PlayerID,
			Name:         e.Name,
			Seat:         e.Seat,
			Chips:        e.Amount,
			Folded:       true, // Folded until next hand
			EnvidoFolded: true,
		}
	case EvPlayerLeft:
		p.Left = true
		if m.StateID == StateWaiting {
			m.Players[e.Seat] = nil
		}
	case EvSeatFreed:
		m.Players[e.Seat] = nil
	case EvTurnTimedOut:
		p.Timeouts++
	case EvPlayerBack:
		p.Timeouts = 0
	case EvTableCleared:
		m.reset()
	case EvGameOver:
		m.Winner = e.Seat
	case EvMoved:
		m.setState(e.State)
		m.Stage = e.Stage
		m.ActorSeat = e.Seat

	case EvNewHandStarted:
		m.newHand(e.Seat)
		m.NextBlindRaise = e.NextRaise
	case EvDealt:
		for i, hand := range e.Hands {
			if m.Players[i] != nil {
				m.Players[i].Hand = slices.Clone(hand)
			}
		}
		m.Muestra = nil
		m.hiddenMuestra = e.Card
	case EvBlindsRaised:
		m.SB *= 2
		m.BB = e.Amount
	case EvBlindsPosted:
		// The envido blind does not count toward BetThisRound, which sets the
		// call floor for truco.
		if e.EnvidoCtx {
			p.Chips -= e.Amount
			p.EnvidoBlind = e.Amount
			p.EnvidoCommitted += e.Amount
			m.EnvidoPot += e.Amount
		} else {
			m.bet(p, e.Amount, false)
			m.CurrentBet = m.BB
		}
	case EvMuestraRevealed:
		m.Muestra = e.Card

	case EvChecked:
		if e.EnvidoCtx {
			p.EnvidoActed = true
		}
	case EvCalled:
		m.bet(p, e.Amount, e.EnvidoCtx)
	case EvRaised:
		m.bet(p, e.Amount-p.BetThisRound, e.EnvidoCtx)
		m.CurrentBet = e.Amount
		m.LastRaiserSeat = e.Seat
		if m.StateID == StatePlaying {
			m.OpenRaiserSeat = e.Seat // remember who interrupted card play
		}
	case EvBetsCleared:
		m.resetBettingRound()
	case EvFolded:
		if e.EnvidoCtx {
			p.EnvidoFolded = true
			p.EnvidoActed = true
		} else {
			m.foldTruco(p)
		}

	case EvCardPlayed:
		m.playCard(p, *e.Card)
	case EvTrickWon:
		m.Tricks[e.Trick].Winner = rules.Parda
		if len(e.Winners) == 1 {
			m.Tricks[e.Trick].Winner = e.Winners[0]
		}
		m.OpenRaiserSeat = 255
		if e.Trick == 0 {
			m.envidoPhase = EnvidoDone
		}

	case EvEnvidoOpened:
		m.saveBettingRound()
		// The envido round tracks only envido chips, not leftover truco blinds.
		for _, pl := range m.Players {
			if pl != nil {
				pl.BetThisRound = pl.EnvidoBlind
			}
		}
		owed := max(e.Amount-p.EnvidoBlind, 0)
		p.Chips -= owed
		p.BetThisRound = e.Amount
		p.EnvidoCommitted += owed
		p.EnvidoActed = true
		m.EnvidoPot += owed
		m.CurrentBet = e.Amount
		m.LastRaiserSeat = e.Seat
		m.envidoPhase = EnvidoOpen
	case EvEnvidoLastRound:
		m.saveBettingRound()
		m.envidoPhase = EnvidoOpen
		m.LastRaiserSeat = e.Seat // a round of checks closes when the turn returns here
	case EvEnvidoSatOut:
		p.EnvidoFolded = true
	case EvEnvidoPhase:
		m.envidoPhase = e.Phase
	case EvAnnounced:
		m.EnvidoScores[e.Seat] = e.Score
	case EvEnvidoWon:
		m.envidoWinnerSeat = e.Seat
	case EvEnvidoResumed:
		m.restoreBettingRound()

	case EvPotAwarded:
		p.Chips += e.Amount
		if e.EnvidoCtx {
			m.EnvidoPot -= e.Amount
		} else {
			m.MainPot -= e.Amount
		}

	case EvHandWon, EvEnvidoReveal, EvPlayerEliminated:
		// Facts for replays. The events around them move the chips and the seats.
	default:
		panic(fmt.Sprintf("event %v does not belong in the log", e.Kind))
	}
}

func (m *Match) configure(s Settings) {
	if s.Seats != len(m.Players) {
		players := make([]*PlayerState, s.Seats)
		copy(players, m.Players)
		m.Players = players
		if int(m.Dealer) >= s.Seats {
			m.Dealer = 0
		}
	}
	// The blinds may have gone up. Saving them unchanged must not move the start.
	if s.SB != m.SB || s.BB != m.BB {
		m.SB, m.BB = s.SB, s.BB
		m.StartSB, m.StartBB = s.SB, s.BB
	}
	m.DefaultStack = s.Stack
	// A new pace restarts the clock.
	if s.BlindRaiseEvery != m.BlindRaiseEvery {
		m.BlindRaiseEvery = s.BlindRaiseEvery
		m.NextBlindRaise = time.Time{}
	}
	m.withMuestra = s.WithMuestra
	m.NoFlor = s.NoFlor
}

// newHand resets everything that lasts one hand.
func (m *Match) newHand(dealer uint8) {
	m.Dealer = dealer
	for _, p := range m.Players {
		if p == nil {
			continue
		}
		p.Hand = nil
		p.Played = nil
		p.Folded = false
		p.EnvidoFolded = false
		p.EnvidoCommitted = 0
		p.EnvidoActed = false
		p.BetThisRound = 0
		p.EnvidoBlind = 0
		p.CommittedThisHand = 0
	}
	m.MainPot = 0
	m.EnvidoPot = 0
	m.Tricks = [3]TrickResult{}
	m.TrickBest = [3][]uint8{}
	m.resetEnvidoScores()
	m.envidoPhase = EnvidoAvailable
	m.CurrentBet = 0
	m.LastRaiserSeat = 255
	m.OpenRaiserSeat = 255
	m.preEnvidoSnapshot = BettingRoundSnapshot{ActorSeat: 255, LastRaiser: 255}
	m.envidoWinnerSeat = 255
	// Frozen for the hand: a player who sits mid-hand would shift BlindSeats.
	m.handSBSeat, m.handBBSeat = m.BlindSeats()
}

// bet moves chips from a player to one of the pots.
func (m *Match) bet(p *PlayerState, amount int, envido bool) {
	p.Chips -= amount
	p.BetThisRound += amount
	if envido {
		p.EnvidoCommitted += amount
		p.EnvidoActed = true
		m.EnvidoPot += amount
	} else {
		p.CommittedThisHand += amount
		m.MainPot += amount
	}
}

// playCard moves a card from the hand to the current trick.
func (m *Match) playCard(p *PlayerState, card Card) {
	i := slices.Index(p.Hand, card)
	p.Hand = slices.Delete(p.Hand, i, i+1)
	p.Played = append(p.Played, card)

	trick := &m.Tricks[m.currentTrickIndex()]
	if len(trick.Cards) < len(m.Players) {
		cards := make([]Card, len(m.Players))
		copy(cards, trick.Cards)
		trick.Cards = cards
	}
	trick.Cards[p.Seat] = m.transformCard(card)
	m.markTricks()
}

// restoreBettingRound brings back the round that saveBettingRound recorded.
func (m *Match) restoreBettingRound() {
	snap := m.preEnvidoSnapshot
	m.CurrentBet = snap.CurrentBet
	m.LastRaiserSeat = snap.LastRaiser
	m.Stage = snap.Stage
	for i, p := range m.Players {
		if p != nil && i < len(snap.BetsBySeat) {
			p.BetThisRound = snap.BetsBySeat[i]
		}
	}
}
