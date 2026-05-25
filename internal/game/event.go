package game

// EventKind identifies what happened in an event.
type EventKind uint8

const (
	EvCardPlayed EventKind = iota
	EvChecked
	EvCalled
	EvRaised
	EvFolded
	EvEnvidoOpened
	EvAnnounced
	EvTrickWon
	EvHandWon
	EvPotAwarded
	EvBlindsPosted
	EvNewHandStarted
	EvPhaseChanged
	EvTurnAdvanced
	EvGameOver
	EvDealt // cards dealt; carries no card data (cards are in PlayerState.Hand)
	EvPlayerSat
	EvTurnTimedOut
	EvPlayerEliminated // player ran out of chips and was removed from the table
	EvSettled          // hand fully settled; room should schedule next hand
	EvEnvidoReveal    // envido winner reveals full hand at hand end
)

// Event describes something that happened as a result of an Apply call.
// Fields are populated based on Kind; unused fields are zero.
type Event struct {
	Kind      EventKind
	Seat      uint8   // acting seat (255 = none)
	Card      *Card   // EvCardPlayed
	Amount    int     // EvRaised, EvCalled, EvEnvidoOpened, EvPotAwarded
	Score     EnvidoScore // EvAnnounced
	Winners   []uint8 // EvHandWon, EvTrickWon (multiple = parda split or trick parda)
	Cards     []Card  // EvEnvidoReveal: winner's full original hand
	Trick     uint8   // EvTrickWon: which trick (0, 1, 2)
	Stage     Stage   // EvPhaseChanged: new stage
	EnvidoCtx bool    // true when the event relates to the envido side: emitted from EnvidoBettingState, or EvPotAwarded for an envido-pot award
}

// EnvidoKind classifies an envido declaration.
type EnvidoKind uint8

const (
	EnvidoKindUndeclared EnvidoKind = iota
	EnvidoKindPoints                // 0–33 regular envido/envido
	EnvidoKindFlor                  // flor (pieza-based)
)

func (k EnvidoKind) MarshalText() ([]byte, error) {
	switch k {
	case EnvidoKindPoints:
		return []byte("points"), nil
	case EnvidoKindFlor:
		return []byte("flor"), nil
	default:
		return []byte("undeclared"), nil
	}
}

// EnvidoScore is a self-describing envido declaration; zero value means undeclared.
type EnvidoScore struct {
	Kind   EnvidoKind `json:"kind"`
	Points int        `json:"points,omitempty"`
}

// EnvidoUndeclared is the zero-value undeclared score.
var EnvidoUndeclared = EnvidoScore{Kind: EnvidoKindUndeclared}
