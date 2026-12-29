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
	EvPlayerEliminated // player ran out of chips; the seat is freed at the next hand
	EvSettled          // hand fully settled; room should schedule next hand
	EvEnvidoReveal    // envido winner reveals full hand at hand end
	EvBlindsRaised    // the blinds went up for this hand; Amount is the new BB
	EvMuestraRevealed // the muestra is turned face-up; Card carries it
	EvPlayerLeft      // player gave up their seat
)

// Event describes something that happened as a result of an Apply call.
// Fields are populated based on Kind; unused fields are zero.
//
// Events come in two flavours:
//
//   - Domain events describe what happened and are replay-relevant. See
//     IsDomain.
//   - Transition signals are transient projection cues for connected
//     clients (turn advanced, phase changed, dealt, etc.) and are not
//     persisted to replays.
type Event struct {
	Kind      EventKind
	Seat      uint8   // acting seat (255 = none)
	Card      *Card   // EvCardPlayed, EvMuestraRevealed
	Amount    int     // EvRaised, EvCalled, EvEnvidoOpened, EvPotAwarded
	Score     EnvidoScore // EvAnnounced
	Winners   []uint8 // EvHandWon, EvTrickWon (several = split pot, or the players who tied the trick)
	Cards     []Card  // EvEnvidoReveal: winner's full original hand
	Trick     uint8   // EvTrickWon: which trick (0, 1, 2)
	Stage     Stage   // EvPhaseChanged: new stage
	EnvidoCtx bool    // true when the event relates to the envido side: emitted from EnvidoBettingState, or EvPotAwarded for an envido-pot award
	Refund    bool    // EvPotAwarded: the unplayed envido blind going back to the BB
}

// IsDomain reports whether the event carries information needed to recreate
// the real game: payouts, envido declarations, truco raises/bets, folds, and
// trick/hand outcomes. Bookkeeping events (phase changes, turn advances,
// dealt, sat, blinds, etc.) are transition signals — deterministic
// consequences of the action history — and return false.
func (e Event) IsDomain() bool {
	switch e.Kind {
	case EvFolded,
		EvRaised,
		EvCalled,
		EvEnvidoOpened,
		EvAnnounced,
		EvEnvidoReveal,
		EvTrickWon,
		EvHandWon,
		EvPotAwarded:
		return true
	}
	return false
}

// EnvidoKind classifies an envido declaration.
type EnvidoKind uint8

const (
	EnvidoKindUndeclared EnvidoKind = iota
	EnvidoKindPoints                // 0–33 regular envido, up to 37 with a pieza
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

func (k *EnvidoKind) UnmarshalText(b []byte) error {
	switch string(b) {
	case "points":
		*k = EnvidoKindPoints
	case "flor":
		*k = EnvidoKindFlor
	default:
		*k = EnvidoKindUndeclared
	}
	return nil
}

// EnvidoScore is a self-describing envido declaration; zero value means undeclared.
type EnvidoScore struct {
	Kind   EnvidoKind `json:"kind"`
	Points int        `json:"points,omitempty"`
}

// EnvidoUndeclared is the zero-value undeclared score.
var EnvidoUndeclared = EnvidoScore{Kind: EnvidoKindUndeclared}
