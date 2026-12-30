package game

// State is the FSM state interface. Each concrete state handles validation,
// mutation, and transition for its own set of actions.
type State interface {
	StateID() StateID
	ValidActions(m *Match, seat Seat) []ActionKind
	Apply(m *Match, a Action) ([]Event, error)
}
