package game

import "errors"

// EndState is the terminal FSM state. The match is over; no actions are accepted.
type EndState struct{ match *Match }

func (s *EndState) StateID() StateID { return StateEnd }

func (s *EndState) ValidActions(_ *Match, _ Seat) []ActionKind { return nil }

func (s *EndState) Apply(_ *Match, _ Action) ([]Event, error) {
	return nil, errors.New("la partida terminó")
}
