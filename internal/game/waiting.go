package game

import "fmt"

type WaitingState struct{ match *Match }

func (s *WaitingState) StateID() StateID { return StateWaiting }

func (s *WaitingState) ValidActions(m *Match, seat int) []ActionKind {
	if m.Players[seat] == nil {
		return []ActionKind{Sit}
	}
	return nil
}

func (s *WaitingState) Apply(m *Match, a Action) ([]Event, error) {
	if a.Kind != Sit {
		return nil, fmt.Errorf("only Sit is valid while waiting for players")
	}
	return m.applySit(a)
}
