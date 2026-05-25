package game

// Stage tracks which phase of the hand we are in.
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
type StateID uint8

const (
	StatePlaying StateID = iota
	StateTrucoBetting
	StateEnvidoBetting
	StateEnvidoReveal
	StateWaiting
	StateEnd
)

func (s StateID) String() string {
	return [...]string{"Playing", "TrucoBetting", "EnvidoBetting", "EnvidoReveal", "Waiting", "End"}[s]
}
