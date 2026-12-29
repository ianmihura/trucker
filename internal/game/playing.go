package game

import (
	"fmt"
	"slices"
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
	if uint8(seat) != m.OpenRaiserSeat && p.Chips > 0 && m.othersCanBet(seat) {
		actions = append(actions, RaiseTruco)
	}
	if m.Stage <= Hand1 && m.canOpenEnvido(seat) {
		actions = append(actions, RaiseEnvido)
	}
	return actions
}

func (s *PlayingState) Apply(m *Match, a Action) ([]Event, error) {
	p := m.Players[a.Seat]
	if p.Folded {
		return nil, fmt.Errorf("el asiento %d ya no juega esta ronda", a.Seat)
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
	return nil, fmt.Errorf("jugada inválida: %v", a.Kind)
}

func (s *PlayingState) applyRaiseEnvido(m *Match, a Action) ([]Event, error) {
	if a.Seat != m.ActorSeat {
		return nil, fmt.Errorf("no es tu turno")
	}
	if m.EnvidoPhase() != EnvidoAvailable {
		return nil, fmt.Errorf("el envido está cerrado")
	}
	if m.Stage > Hand1 {
		return nil, fmt.Errorf("el envido solo se puede cantar en primera")
	}
	if a.Amount < m.BB {
		return nil, fmt.Errorf("el envido tiene que ser de al menos 1 BB ($%d)", m.BB)
	}
	return m.openEnvido(a)
}

func (s *PlayingState) applyRaiseTruco(m *Match, a Action) ([]Event, error) {
	if a.Seat != m.ActorSeat {
		return nil, fmt.Errorf("no es tu turno")
	}
	if a.Seat == m.OpenRaiserSeat {
		return nil, fmt.Errorf("ya cantaste truco en esta mano")
	}
	if a.Amount <= m.CurrentBet {
		return nil, fmt.Errorf("tenés que subir la apuesta de $%d", m.CurrentBet)
	}

	p := m.Players[a.Seat]
	owed := a.Amount - p.BetThisRound
	if p.Chips < owed {
		return nil, fmt.Errorf("no te alcanzan las fichas")
	}
	p.Chips -= owed
	p.BetThisRound += owed
	p.CommittedThisHand += owed
	m.MainPot += owed
	m.CurrentBet = a.Amount
	m.LastRaiserSeat = a.Seat
	m.OpenRaiserSeat = a.Seat // remember who interrupted card play

	m.ActorSeat = m.nextBettingActiveSeatAfter(a.Seat)
	m.CState = &MidHandTrucoRaiseState{match: m}
	m.StateID = StateMidHandTrucoRaise

	return []Event{
		{Kind: EvRaised, Seat: a.Seat, Amount: a.Amount},
		{Kind: EvTurnAdvanced, Seat: m.ActorSeat},
	}, nil
}

func (s *PlayingState) applyFold(m *Match, a Action) ([]Event, error) {
	if a.Seat != m.ActorSeat {
		return nil, fmt.Errorf("no es tu turno")
	}
	m.foldTruco(m.Players[a.Seat])
	evs := []Event{{Kind: EvFolded, Seat: a.Seat}}
	if m.activeSeatCount() == 1 {
		evs = append(evs, m.settle()...)
		return evs, nil
	}
	// A mid-hand fold can retroactively change the effective winners of
	// already-resolved tricks. If that decides the hand, settle now.
	if m.decidedAfterTwo() {
		evs = append(evs, m.settle()...)
		return evs, nil
	}
	if tIdx := m.currentTrickIndex(); m.trickComplete(tIdx) {
		return append(evs, m.resolveTrick(tIdx)...), nil
	}
	m.ActorSeat = m.nextActiveSeatAfter(a.Seat)
	evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})
	return evs, nil
}

func (s *PlayingState) applyPlayCard(m *Match, a Action) ([]Event, error) {
	if a.Seat != m.ActorSeat {
		return nil, fmt.Errorf("no es tu turno")
	}
	if a.Card == nil {
		return nil, fmt.Errorf("falta la carta")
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
		return nil, fmt.Errorf("no tenés la carta %v", card)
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

	m.markTricks()
	best := m.TrickBest[tIdx]
	trick.Winner = rules.Parda
	if len(best) == 1 {
		trick.Winner = best[0]
	}

	evs := []Event{{Kind: EvTrickWon, Trick: uint8(tIdx), Winners: best}}

	// Advance stage or settle.
	switch m.Stage {
	case Hand1:
		m.envidoPhase = EnvidoDone
		m.OpenRaiserSeat = 255
		m.Stage = Hand2
		m.ActorSeat = m.trickLeader(trick.Winner, m.postFlopFirstActor())
		evs = append(evs, Event{Kind: EvPhaseChanged, Stage: m.Stage})
		evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})
	case Hand2:
		if m.decidedAfterTwo() {
			evs = append(evs, m.settle()...)
			return evs
		}
		m.Stage = Hand3
		m.OpenRaiserSeat = 255
		m.ActorSeat = m.trickLeader(trick.Winner, m.postFlopFirstActor())
		evs = append(evs, Event{Kind: EvPhaseChanged, Stage: m.Stage})
		evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})
	case Hand3:
		evs = append(evs, m.settle()...)
	}
	return evs
}

// effectiveTrickBest returns the seats with the best card in m.Tricks[tIdx],
// leaving out the cards of folded players. Several seats means a parda.
func (m *Match) effectiveTrickBest(tIdx int) []uint8 {
	plays := slices.Clone(m.Tricks[tIdx].Cards)
	for i, p := range m.Players {
		if p != nil && p.Folded && i < len(plays) {
			plays[i] = Card{}
		}
	}
	return rules.TrickBest(plays)
}

// markTricks records who holds each played trick. It runs again on every fold,
// since a fold can hand a past trick to someone else.
func (m *Match) markTricks() {
	for i := range m.TrickBest {
		m.TrickBest[i] = nil
		if m.trickFullyPlayed(i) {
			m.TrickBest[i] = m.effectiveTrickBest(i)
		}
	}
}

// decidedAfterTwo reports whether the first two tricks alone settle the hand.
// It uses the current fold state, since a fold can hand a past trick to someone else.
func (m *Match) decidedAfterTwo() bool {
	return m.trickFullyPlayed(0) && m.trickFullyPlayed(1) && rules.DecidedAfterTwo(m.Tricks, m.foldedSeats())
}

// trickFullyPlayed reports whether every currently non-folded, seated player
// has contributed a card to trick tIdx.
func (m *Match) trickFullyPlayed(tIdx int) bool {
	trick := &m.Tricks[tIdx]
	if len(trick.Cards) == 0 {
		return false
	}
	for i, p := range m.Players {
		if p == nil || p.Folded {
			continue
		}
		if i >= len(trick.Cards) || trick.Cards[i].Rank == 0 {
			return false
		}
	}
	return true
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
