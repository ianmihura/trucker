package game

// Stage tracks which phase of the hand we are in. The numbers are stored in
// the event log: only add at the end.
type Stage uint8

const (
	PreFlop Stage = iota // blind posting and pre-card betting
	Hand1                // first trick
	Hand2                // second trick
	Hand3                // third trick
	Settled              // hand settled; next StartHand pending or match over
)

func (s Stage) String() string {
	return [...]string{"PreFlop", "Hand1", "Hand2", "Hand3", "Settled"}[s]
}

// StateID is the serialisable identifier for the current FSM state.
//
// StateTrucoBetting is retained as a *logical* state used by the wire
// protocol and by the bot view: both StatePreFlopBlind and
// StateMidHandTrucoRaise project to the wire string "TrucoBetting", and
// the bot's parseStateID maps that wire string back to StateTrucoBetting.
// The runtime FSM never holds StateTrucoBetting as its concrete state —
// concrete states are StatePreFlopBlind and StateMidHandTrucoRaise, each
// with their own close condition and transition target.
//
// The numbers are stored in the event log: only add at the end.
type StateID uint8

const (
	StatePlaying StateID = iota
	StateTrucoBetting
	StateEnvidoBetting
	StateEnvidoReveal
	StateWaiting
	StateEnd
	StatePreFlopBlind
	StateMidHandTrucoRaise
)

func (s StateID) String() string {
	switch s {
	case StatePlaying:
		return "Playing"
	case StateTrucoBetting:
		return "TrucoBetting"
	case StateEnvidoBetting:
		return "EnvidoBetting"
	case StateEnvidoReveal:
		return "EnvidoReveal"
	case StateWaiting:
		return "Waiting"
	case StateEnd:
		return "End"
	case StatePreFlopBlind:
		return "PreFlopBlind"
	case StateMidHandTrucoRaise:
		return "MidHandTrucoRaise"
	default:
		return "Unknown"
	}
}

// WireName returns the state name as emitted on the wire. Both pre-flop blind
// and mid-hand truco raise are collapsed to "TrucoBetting" so existing
// frontend and bot consumers keep working unchanged. Backend FSM code should
// keep using the concrete StateID; only the projection layer needs WireName.
func (s StateID) WireName() string {
	switch s {
	case StatePreFlopBlind, StateMidHandTrucoRaise:
		return "TrucoBetting"
	default:
		return s.String()
	}
}
