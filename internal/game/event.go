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
	Score     int     // EvAnnounced
	Winners   []uint8 // EvHandWon, EvTrickWon (multiple = parda split or trick parda)
	Cards     []Card  // EvEnvidoReveal: winner's full original hand
	Trick     uint8   // EvTrickWon: which trick (0, 1, 2)
	Stage     Stage   // EvPhaseChanged: new stage
	EnvidoCtx bool    // true when the event relates to the envido side: emitted from EnvidoBettingState, or EvPotAwarded for an envido-pot award
}

// EnvidoScore encodes a player's envido declaration.
// 0–33:    declared score
// 100–133: "son buenas" — player ceded; value is winner_score + 100
// 199:     flor declared without point detail
// 200–254: flor with known points: flor_points + 200
// 255:     undeclared
type EnvidoScore uint8

const (
	EnvidoUndeclared EnvidoScore = 255
	EnvidoFlor       EnvidoScore = 199
)

// IsDeclared reports whether the score has been announced.
func (e EnvidoScore) IsDeclared() bool { return e != EnvidoUndeclared }

// IsFlor reports whether the score represents a flor.
func (e EnvidoScore) IsFlor() bool { return e >= 199 && e <= 254 }

// IsSonBuenas reports whether the player ceded.
func (e EnvidoScore) IsSonBuenas() bool { return e >= 100 && e < 199 }

// Points returns the raw numeric envido score (0–33), or 0 for flor/son-buenas.
func (e EnvidoScore) Points() EnvidoScore {
	if e < 100 {
		return e
	} else if e >= 200 && e <= 254 {
		return e - 200
	} else {
		return 0
	}
}
