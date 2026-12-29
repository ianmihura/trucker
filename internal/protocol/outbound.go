package protocol

import (
	"encoding/json"

	"trucker/internal/game"
)

// EnvelopeStateUpdate is the top-level STATE_UPDATE message sent to clients.
type EnvelopeStateUpdate struct {
	Type     string   `json:"type"`
	Payload  Snapshot `json:"payload"`
}

// EnvelopeError is the top-level ERROR message.
type EnvelopeError struct {
	Type    string       `json:"type"`
	Payload ErrorPayload `json:"payload"`
}

type ErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Snapshot is the per-seat view of the match.
type Snapshot struct {
	MatchID      string       `json:"match_id"`
	Stage        string       `json:"stage"`
	State        string       `json:"state"`
	ActorSeat    uint8        `json:"actor_seat"`
	Pots         Pots         `json:"pots"`
	Muestra      *game.Card   `json:"muestra,omitempty"`
	WithMuestra  bool         `json:"with_muestra,omitempty"`
	NoFlor       bool         `json:"no_flor,omitempty"`
	TrickWinners [][]int      `json:"trick_winners"`         // per trick, the seats that hold it; not []uint8, see WireEvent
	WinnerSeat   uint8        `json:"winner_seat"` // 255 until the match ends
	YourSeat     uint8        `json:"your_seat"`
	YourEnvido   *game.EnvidoScore `json:"your_envido,omitempty"`
	Seats        []SeatView   `json:"seats"`
	ValidActions []ActionInfo `json:"valid_actions"`
	Events       []WireEvent  `json:"events"`
	SB           int          `json:"sb"`
	BB           int          `json:"bb"`
	BlindsRaiseAt string      `json:"blinds_raise_at,omitempty"` // empty when the blinds stay fixed
	CurrentBet   int          `json:"current_bet"`
	Deadline     string       `json:"deadline,omitempty"`
	TurnDuration int          `json:"turn_duration,omitempty"`
}

type ActionInfo struct {
	Kind    string          `json:"kind"`
	Label   string          `json:"label"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// RaisePayload is attached to Raise / RaiseTruco / RaiseEnvido actions.
type RaisePayload struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

type SeatView struct {
	Index        int         `json:"index"`
	Occupied     bool        `json:"occupied"`
	Name         string      `json:"name,omitempty"`
	Chips        int         `json:"chips,omitempty"`
	Hand         []game.Card `json:"hand,omitempty"`       // Only for YourSeat
	HandCount    int         `json:"hand_count,omitempty"` // For others
	Played       []game.Card `json:"played,omitempty"`
	Folded          bool        `json:"folded,omitempty"`
	EnvidoFolded    bool        `json:"envido_folded,omitempty"`
	EnvidoCommitted int         `json:"envido_committed,omitempty"`
	EnvidoActed     bool        `json:"envido_acted,omitempty"`
	TrucoActed      bool        `json:"truco_acted,omitempty"`
	BetThisRound    int         `json:"bet_this_round,omitempty"`
	Away            bool        `json:"away,omitempty"` // stopped answering; their turns are played at once
	Left            bool        `json:"left,omitempty"`
	IsActing        bool        `json:"is_acting,omitempty"`
	IsDealer     bool        `json:"is_dealer,omitempty"`
	IsSB         bool        `json:"is_sb,omitempty"`
	IsBB         bool        `json:"is_bb,omitempty"`
}

// Pots holds the current chip totals for each betting pool.
type Pots struct {
	Main          int  `json:"main"`
	Envido        int  `json:"envido"`
	EnvidoSettled bool `json:"envido_settled,omitempty"`
}

// WireEvent is the public, per-seat-redacted representation of a game.Event.
type WireEvent struct {
	Kind    string      `json:"kind"`
	Seat    uint8       `json:"seat"`
	Card    *game.Card  `json:"card,omitempty"`    // EvCardPlayed, EvMuestraRevealed
	Amount  int         `json:"amount,omitempty"`  // EvCalled, EvRaised, EvPotAwarded, EvBlindsPosted
	Score   *game.EnvidoScore `json:"score,omitempty"` // EvAnnounced
	Winners []int       `json:"winners,omitempty"` // EvHandWon, EvTrickWon; not []uint8, which JSON encodes as base64
	Cards   []game.Card `json:"cards,omitempty"`   // EvEnvidoReveal: winner's full hand
	Stage   string      `json:"stage,omitempty"`   // EvPhaseChanged
	Envido  bool        `json:"envido,omitempty"`  // emitted from EnvidoBettingState
	Refund  bool        `json:"refund,omitempty"`  // EvPotAwarded: unplayed envido blind returned to the BB
}

// EncodeError returns a serialized ERROR envelope ready to write to the wire.
func EncodeError(code, message string) []byte {
	b, _ := json.Marshal(map[string]interface{}{
		"type": "ERROR",
		"payload": map[string]string{
			"code":    code,
			"message": message,
		},
	})
	return b
}

func ActionKindString(k game.ActionKind) string {
	switch k {
	case game.PlayCard:
		return "play_card"
	case game.Check:
		return "check"
	case game.Call:
		return "call"
	case game.Raise:
		return "raise"
	case game.Fold:
		return "fold"
	case game.RaiseTruco:
		return "raise_truco"
	case game.RaiseEnvido:
		return "raise_envido"
	case game.Sit:
		return "sit"
	default:
		return "unknown"
	}
}

func eventKindString(k game.EventKind) string {
	switch k {
	case game.EvCardPlayed:
		return "CardPlayed"
	case game.EvChecked:
		return "Checked"
	case game.EvCalled:
		return "Called"
	case game.EvRaised:
		return "Raised"
	case game.EvFolded:
		return "Folded"
	case game.EvEnvidoOpened:
		return "EnvidoOpened"
	case game.EvAnnounced:
		return "Announced"
	case game.EvTrickWon:
		return "TrickWon"
	case game.EvHandWon:
		return "HandWon"
	case game.EvPotAwarded:
		return "PotAwarded"
	case game.EvBlindsPosted:
		return "BlindsPosted"
	case game.EvBlindsRaised:
		return "BlindsRaised"
	case game.EvNewHandStarted:
		return "NewHandStarted"
	case game.EvPhaseChanged:
		return "PhaseChanged"
	case game.EvTurnAdvanced:
		return "TurnAdvanced"
	case game.EvGameOver:
		return "GameOver"
	case game.EvDealt:
		return "Dealt"
	case game.EvPlayerSat:
		return "PlayerSat"
	case game.EvTurnTimedOut:
		return "TurnTimedOut"
	case game.EvPlayerEliminated:
		return "PlayerEliminated"
	case game.EvPlayerLeft:
		return "PlayerLeft"
	case game.EvSettled:
		return "Settled"
	case game.EvEnvidoReveal:
		return "EnvidoReveal"
	case game.EvMuestraRevealed:
		return "MuestraRevealed"
	default:
		return "Unknown"
	}
}
