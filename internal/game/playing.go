package game

import (
	"fmt"
	"slices"

	"trucker/internal/card"
	"trucker/internal/game/rules"
)

// PlayingState handles card play, truco raises, and fold during tricks.
type PlayingState struct{ match *Match }

func (s *PlayingState) StateID() StateID { return StatePlaying }

func (s *PlayingState) ValidActions(m *Match, seat Seat) []ActionKind {
	p := m.Players[seat]
	if p.Folded {
		return nil
	}

	if !m.ActorSeat.Is(seat) {
		return nil
	}

	actions := []ActionKind{PlayCard, Fold}
	if !m.OpenRaiserSeat.Is(seat) && p.Chips > 0 && m.othersCanBet(seat) {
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
	if !m.ActorSeat.Is(a.Seat) {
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
	if !m.ActorSeat.Is(a.Seat) {
		return nil, fmt.Errorf("no es tu turno")
	}
	if m.OpenRaiserSeat.Is(a.Seat) {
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
	ev := m.emit(Event{Kind: EvRaised, Seat: At(a.Seat), Amount: a.Amount})
	m.moveTo(StateMidHandTrucoRaise, m.Stage, m.nextBettingActiveSeatAfter(a.Seat))
	return []Event{ev, {Kind: EvTurnAdvanced, Seat: m.ActorSeat}}, nil
}

func (s *PlayingState) applyFold(m *Match, a Action) ([]Event, error) {
	if !m.ActorSeat.Is(a.Seat) {
		return nil, fmt.Errorf("no es tu turno")
	}
	evs := []Event{m.emit(Event{Kind: EvFolded, Seat: At(a.Seat)})}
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
	m.setActor(m.nextActiveSeatAfter(a.Seat))
	evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})
	return evs, nil
}

func (s *PlayingState) applyPlayCard(m *Match, a Action) ([]Event, error) {
	if !m.ActorSeat.Is(a.Seat) {
		return nil, fmt.Errorf("no es tu turno")
	}
	if a.Card == nil {
		return nil, fmt.Errorf("falta la carta")
	}

	// Copy the card: a.Card may point into the hand, which shifts when it is played.
	played := *a.Card
	if !slices.Contains(m.Players[a.Seat].Hand, played) {
		return nil, fmt.Errorf("no tenés la carta %v", played)
	}
	tIdx := m.currentTrickIndex()
	evs := []Event{m.emit(Event{Kind: EvCardPlayed, Seat: At(a.Seat), Card: &played})}

	// Check if trick is complete (all non-folded played).
	if m.trickComplete(tIdx) {
		tEvs := m.resolveTrick(tIdx)
		evs = append(evs, tEvs...)
	} else {
		m.setActor(m.nextActiveSeatAfter(a.Seat))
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
	evs := []Event{m.emit(Event{Kind: EvTrickWon, Trick: uint8(tIdx), Winners: m.effectiveTrickBest(tIdx)})}
	// The winner leads the next trick. After a parda the small blind does.
	leader := m.postFlopFirstActor()
	if outcome := m.Tricks[tIdx].Outcome; outcome.Kind == card.Won {
		leader = At(outcome.Winner)
	}

	// Advance stage or settle.
	switch m.Stage {
	case Hand1:
		m.moveTo(m.StateID, Hand2, leader)
		evs = append(evs, Event{Kind: EvPhaseChanged, Stage: m.Stage})
		evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})
	case Hand2:
		if m.decidedAfterTwo() {
			evs = append(evs, m.settle()...)
			return evs
		}
		m.moveTo(m.StateID, Hand3, leader)
		evs = append(evs, Event{Kind: EvPhaseChanged, Stage: m.Stage})
		evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})
	case Hand3:
		evs = append(evs, m.settle()...)
	}
	return evs
}

// effectiveTrickBest returns the seats with the best card in m.Tricks[tIdx],
// leaving out the cards of folded players. Several seats means a parda.
func (m *Match) effectiveTrickBest(tIdx int) []Seat {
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

// postFlopFirstActor returns the frozen hand SB (skipping folded) — used for Hand1 and as parda
// fallback. Uses m.handSBSeat rather than a live BlindSeats() call so that late-joining players
// cannot shift the SB seat mid-hand.
func (m *Match) postFlopFirstActor() OptSeat {
	sb := m.handSBSeat
	if p := m.playerAt(sb); p != nil && !p.Folded {
		return sb
	}
	return m.nextActiveSeatAfter(sb.Seat)
}
