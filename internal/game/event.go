package game

import (
	"encoding/json"
	"fmt"
	"time"
)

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
	EvDealt // carries every hand and the hidden muestra: never send those to clients
	EvPlayerSat
	EvTurnTimedOut
	EvPlayerEliminated // player ran out of chips; the seat is freed at the next hand
	EvSettled          // hand fully settled; room should schedule next hand
	EvEnvidoReveal     // envido winner reveals full hand at hand end
	EvBlindsRaised     // the blinds went up for this hand; Amount is the new BB
	EvMuestraRevealed  // the muestra is turned face-up; Card carries it
	EvPlayerLeft       // player gave up their seat

	// The rest are only for the log. Clients never see them.
	EvConfigured      // the table settings changed; always the first event of a room
	EvPlayerBack      // an away player answered again
	EvSeatFreed       // a broke or gone player's chair is empty
	EvTableCleared    // everyone is out; the table waits for players
	EvMoved           // the state, the stage or the actor changed
	EvBetsCleared     // a betting round ended
	EvEnvidoPhase     // the envido window moved to Phase
	EvEnvidoSatOut    // out of the envido without a bet in it
	EvEnvidoLastRound // the round that follows the muestra; Seat acts first
	EvEnvidoResumed   // back to the betting round that envido interrupted
	EvEnvidoWon       // won a contested envido, so this hand is shown at the end
)

// eventNames are stored in the database and sent to clients. Never rename one.
var eventNames = [...]string{
	EvCardPlayed:       "CardPlayed",
	EvChecked:          "Checked",
	EvCalled:           "Called",
	EvRaised:           "Raised",
	EvFolded:           "Folded",
	EvEnvidoOpened:     "EnvidoOpened",
	EvAnnounced:        "Announced",
	EvTrickWon:         "TrickWon",
	EvHandWon:          "HandWon",
	EvPotAwarded:       "PotAwarded",
	EvBlindsPosted:     "BlindsPosted",
	EvNewHandStarted:   "NewHandStarted",
	EvPhaseChanged:     "PhaseChanged",
	EvTurnAdvanced:     "TurnAdvanced",
	EvGameOver:         "GameOver",
	EvDealt:            "Dealt",
	EvPlayerSat:        "PlayerSat",
	EvTurnTimedOut:     "TurnTimedOut",
	EvPlayerEliminated: "PlayerEliminated",
	EvSettled:          "Settled",
	EvEnvidoReveal:     "EnvidoReveal",
	EvBlindsRaised:     "BlindsRaised",
	EvMuestraRevealed:  "MuestraRevealed",
	EvPlayerLeft:       "PlayerLeft",
	EvConfigured:       "Configured",
	EvPlayerBack:       "PlayerBack",
	EvSeatFreed:        "SeatFreed",
	EvTableCleared:     "TableCleared",
	EvMoved:            "Moved",
	EvBetsCleared:      "BetsCleared",
	EvEnvidoPhase:      "EnvidoPhase",
	EvEnvidoSatOut:     "EnvidoSatOut",
	EvEnvidoLastRound:  "EnvidoLastRound",
	EvEnvidoResumed:    "EnvidoResumed",
	EvEnvidoWon:        "EnvidoWon",
}

func (k EventKind) String() string { return eventNames[k] }

func ParseEventKind(name string) (EventKind, error) {
	for k, n := range eventNames {
		if n == name {
			return EventKind(k), nil
		}
	}
	return 0, fmt.Errorf("unknown event kind %q", name)
}

// Event describes something that happened in a match.
// Fields are populated based on Kind; unused fields are zero.
//
// Events come in two flavours:
//
//   - Domain events are the truth: Match changes only through them, and the
//     store keeps them. See IsDomain and Match.on.
//   - Transition signals are cues for connected clients. They change nothing
//     and are not stored.
//
// The JSON names are stored in the database. Never rename one.
type Event struct {
	Kind      EventKind   `json:"-"`                   // stored in its own column
	Seat      uint8       `json:"seat"`                // acting seat (255 = none); EvNewHandStarted: the dealer
	Card      *Card       `json:"card,omitempty"`      // EvCardPlayed, EvMuestraRevealed; EvDealt: the hidden muestra
	Amount    int         `json:"amount,omitempty"`    // EvRaised, EvCalled, EvEnvidoOpened, EvPotAwarded; EvPlayerSat: starting chips
	Score     EnvidoScore `json:"score,omitzero"`      // EvAnnounced
	Winners   Seats       `json:"winners,omitempty"`   // EvHandWon, EvTrickWon (several = split pot, or the players who tied the trick)
	Cards     []Card      `json:"cards,omitempty"`     // EvEnvidoReveal: winner's full original hand
	Trick     uint8       `json:"trick,omitempty"`     // EvTrickWon: which trick (0, 1, 2)
	Stage     Stage       `json:"stage,omitempty"`     // EvPhaseChanged, EvMoved: new stage
	EnvidoCtx bool        `json:"envido,omitempty"`    // true when the event relates to the envido side: emitted from EnvidoBettingState, or EvPotAwarded for an envido-pot award
	Refund    bool        `json:"refund,omitempty"`    // EvPotAwarded: the unplayed envido blind going back to the BB
	PlayerID  string      `json:"player_id,omitempty"` // EvPlayerSat
	Name      string      `json:"name,omitempty"`      // EvPlayerSat
	Hands     [][]Card    `json:"hands,omitempty"`     // EvDealt: the cards of each seat
	State     StateID     `json:"state,omitempty"`     // EvMoved
	Phase     EnvidoPhase `json:"phase,omitempty"`     // EvEnvidoPhase
	NextRaise time.Time   `json:"next_raise,omitzero"` // EvNewHandStarted: when the blinds go up next
	Settings  *Settings   `json:"settings,omitempty"`  // EvConfigured
}

// IsDomain reports whether the event is part of the log.
func (e Event) IsDomain() bool {
	switch e.Kind {
	case EvTurnAdvanced, EvPhaseChanged, EvSettled:
		return false
	}
	return true
}

// Seats is a list of seat numbers. JSON would encode a plain []uint8 as base64.
type Seats []uint8

func (s Seats) MarshalJSON() ([]byte, error) {
	out := make([]int, len(s))
	for i, seat := range s {
		out[i] = int(seat)
	}
	return json.Marshal(out)
}

func (s *Seats) UnmarshalJSON(b []byte) error {
	var in []int
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	*s = make(Seats, len(in))
	for i, seat := range in {
		(*s)[i] = uint8(seat)
	}
	return nil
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
