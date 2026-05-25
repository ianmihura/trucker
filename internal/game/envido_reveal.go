package game

import "fmt"

type EnvidoRevealState struct{ match *Match }

func (s *EnvidoRevealState) StateID() StateID { return StateEnvidoReveal }

func (s *EnvidoRevealState) ValidActions(m *Match, seat int) []ActionKind { return nil }

func (s *EnvidoRevealState) Apply(m *Match, a Action) ([]Event, error) {
	return nil, fmt.Errorf("no actions accepted during envido reveal")
}
