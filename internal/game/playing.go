package game

import (
	"fmt"
	"trucker/internal/game/rules"
)

// PlayingState handles card play, truco raises, and fold during tricks.
type PlayingState struct{ match *Match }

func (s *PlayingState) StateID() StateID { return StatePlaying }

func (s *PlayingState) ValidActions(m *Match, seat int) []ActionKind {
	p := m.Players[seat]
	if p.Folded {
		return nil
	}

	if uint8(seat) != m.ActorSeat {
		return nil
	}

	actions := []ActionKind{PlayCard, Fold}
	if uint8(seat) != m.OpenRaiserSeat {
		actions = append(actions, RaiseTruco)
	}
	if m.AskEnvidoOpen && m.Stage <= Hand1 {
		actions = append(actions, RaiseEnvido)
	}
	return actions
}

func (s *PlayingState) Apply(m *Match, a Action) ([]Event, error) {
	p := m.Players[a.Seat]
	if p.Folded {
		return nil, fmt.Errorf("seat %d is folded", a.Seat)
	}

	switch a.Kind {
	case RaiseEnvido:
		return s.applyRaiseEnvido(m, a)
	case RaiseTruco:
		return s.applyRaiseTruco(m, a)
	case Fold:
		return s.applyFold(m, a)
	case PlayCard:
		return s.applyPlayCard(m, a)
	}
	return nil, fmt.Errorf("invalid action %v in Playing", a.Kind)
}

func (s *PlayingState) applyRaiseEnvido(m *Match, a Action) ([]Event, error) {
	if a.Seat != m.ActorSeat {
		return nil, fmt.Errorf("not your turn")
	}
	if !m.AskEnvidoOpen {
		return nil, fmt.Errorf("envido betting is closed")
	}
	if m.Stage > Hand1 {
		return nil, fmt.Errorf("envido can only be raised before the second trick")
	}
	if a.Amount < m.BB {
		return nil, fmt.Errorf("envido raise must be at least BB (%d)", m.BB)
	}
	return m.openEnvido(a)
}

func (s *PlayingState) applyRaiseTruco(m *Match, a Action) ([]Event, error) {
	if a.Seat != m.ActorSeat {
		return nil, fmt.Errorf("not your turn")
	}
	if a.Seat == m.OpenRaiserSeat {
		return nil, fmt.Errorf("already raised this stage")
	}
	if a.Amount <= m.CurrentBet {
		return nil, fmt.Errorf("raise must exceed current bet %d", m.CurrentBet)
	}

	p := m.Players[a.Seat]
	owed := a.Amount - p.BetThisRound
	if p.Chips < owed {
		return nil, fmt.Errorf("not enough chips")
	}
	p.Chips -= owed
	p.BetThisRound += owed
	p.CommittedThisHand += owed
	m.MainPot += owed
	m.CurrentBet = a.Amount
	m.LastRaiserSeat = a.Seat
	m.OpenRaiserSeat = a.Seat // remember who interrupted card play

	m.ActorSeat = m.nextActiveSeatAfter(a.Seat)
	m.CState = &TrucoBettingState{match: m}
	m.StateID = StateTrucoBetting

	return []Event{
		{Kind: EvRaised, Seat: a.Seat, Amount: a.Amount},
		{Kind: EvTurnAdvanced, Seat: m.ActorSeat},
	}, nil
}

func (s *PlayingState) applyFold(m *Match, a Action) ([]Event, error) {
	if a.Seat != m.ActorSeat {
		return nil, fmt.Errorf("not your turn")
	}
	m.Players[a.Seat].Folded = true
	evs := []Event{{Kind: EvFolded, Seat: a.Seat}}
	if m.activeSeatCount() == 1 {
		evs = append(evs, m.settle()...)
		return evs, nil
	}
	m.ActorSeat = m.nextActiveSeatAfter(a.Seat)
	evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})
	return evs, nil
}

func (s *PlayingState) applyPlayCard(m *Match, a Action) ([]Event, error) {
	if a.Seat != m.ActorSeat {
		return nil, fmt.Errorf("not your turn")
	}
	if a.Card == nil {
		return nil, fmt.Errorf("card required")
	}

	p := m.Players[a.Seat]

	// Snapshot the card value before any slice mutation. a.Card may point
	// directly into p.Hand (e.g. from lowestCardInHand), and the append below
	// shifts elements in-place, corrupting the value at that address.
	card := *a.Card

	// Find and remove card from hand.
	cardIdx := -1
	for i, c := range p.Hand {
		if c == card {
			cardIdx = i
			break
		}
	}
	if cardIdx < 0 {
		return nil, fmt.Errorf("card %v not in hand", card)
	}
	p.Hand = append(p.Hand[:cardIdx], p.Hand[cardIdx+1:]...)
	p.Played = append(p.Played, card)

	// Record in current trick (UY-transformed for resolution).
	tIdx := m.currentTrickIndex()
	transformed := m.transformCard(card)
	trick := &m.Tricks[tIdx]
	if len(trick.Cards) < len(m.Players) {
		newCards := make([]Card, len(m.Players))
		copy(newCards, trick.Cards)
		trick.Cards = newCards
	}
	trick.Cards[a.Seat] = transformed

	evs := []Event{{Kind: EvCardPlayed, Seat: a.Seat, Card: &card}}

	// Check if trick is complete (all non-folded played).
	if m.trickComplete(tIdx) {
		tEvs := m.resolveTrick(tIdx)
		evs = append(evs, tEvs...)
	} else {
		m.ActorSeat = m.nextActiveSeatAfter(a.Seat)
		evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})
	}

	return evs, nil
}

// trickComplete returns true when every non-folded player has played in trick tIdx.
func (m *Match) trickComplete(tIdx int) bool {
	trick := &m.Tricks[tIdx]
	if len(trick.Cards) == 0 {
		return false
	}
	for i, p := range m.Players {
		if p != nil && !p.Folded && trick.Cards[i].Rank == 0 {
			return false
		}
	}
	return true
}

// resolveTrick scores trick tIdx and advances stage or settles the hand.
func (m *Match) resolveTrick(tIdx int) []Event {
	trick := &m.Tricks[tIdx]

	// Zero folded seats so their cards don't influence trick winner.
	plays := make([]Card, len(trick.Cards))
	copy(plays, trick.Cards)
	for i, p := range m.Players {
		if p != nil && p.Folded && i < len(plays) {
			plays[i] = Card{}
		}
	}

	// Resolve trick with fold-aware cards.
	winner, parda := rules.TrickWinner(plays)
	if parda {
		trick.Winner = rules.Parda
	} else {
		trick.Winner = winner
	}

	evs := []Event{{Kind: EvTrickWon, Trick: uint8(tIdx), Winners: []uint8{trick.Winner}}}

	// Advance stage or settle.
	switch m.Stage {
	case Hand1:
		m.AskEnvidoOpen = false
		m.OpenRaiserSeat = 255
		m.Stage = Hand2
		m.ActorSeat = m.trickLeader(trick.Winner, m.postFlopFirstActor())
		evs = append(evs, Event{Kind: EvPhaseChanged, Stage: m.Stage})
		evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})
	case Hand2:
		t0Winner := m.Tricks[0].Winner
		// Early win: same non-parda seat won both tricks, or trick 1 winner + trick 2 parda.
		if (trick.Winner != rules.Parda && trick.Winner == t0Winner) ||
			(t0Winner != rules.Parda && trick.Winner == rules.Parda) {
			evs = append(evs, m.settle()...)
			return evs
		}
		m.Stage = Hand3
		m.OpenRaiserSeat = 255
		// Trick 2 leader: winner of trick 2, falling back to trick 1 winner, then SB.
		fallback := m.trickLeader(t0Winner, m.postFlopFirstActor())
		m.ActorSeat = m.trickLeader(trick.Winner, fallback)
		evs = append(evs, Event{Kind: EvPhaseChanged, Stage: m.Stage})
		evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})
	case Hand3:
		evs = append(evs, m.settle()...)
	}
	return evs
}

// trickLeader returns winner when it is a real seat, otherwise returns fallback.
// Used to give the trick winner the lead in the next trick; falls back to SB on parda.
func (m *Match) trickLeader(winner, fallback uint8) uint8 {
	if winner != rules.Parda && winner != rules.Unresolved {
		if int(winner) < len(m.Players) && m.Players[winner] != nil && !m.Players[winner].Folded {
			return winner
		}
	}
	return fallback
}

// postFlopFirstActor returns the frozen hand SB (skipping folded) — used for Hand1 and as parda
// fallback. Uses m.handSBSeat rather than a live BlindSeats() call so that late-joining players
// cannot shift the SB seat mid-hand.
func (m *Match) postFlopFirstActor() uint8 {
	sb := m.handSBSeat
	if m.Players[sb] != nil && !m.Players[sb].Folded {
		return sb
	}
	return m.nextActiveSeatAfter(sb)
}
