package protocol

import (
	"encoding/json"
	"fmt"

	"trucker/internal/game"
)

type inboundMessage struct {
	Action  string          `json:"action"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// ParseAction decodes wire JSON into a game.Action.
func ParseAction(raw []byte, playerID string) (game.Action, error) {
	var msg inboundMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return game.Action{}, &Error{Code: "bad_json", Message: err.Error()}
	}

	switch msg.Action {
	case "play_card":
		var p struct {
			Card *game.Card `json:"card"`
		}
		if err := json.Unmarshal(msg.Payload, &p); err != nil || p.Card == nil {
			return game.Action{}, &Error{Code: "missing_field", Message: "play_card requires card"}
		}
		return game.Action{Kind: game.PlayCard, Card: p.Card, PlayerID: playerID}, nil

	case "check":
		return game.Action{Kind: game.Check, PlayerID: playerID}, nil

	case "call":
		return game.Action{Kind: game.Call, PlayerID: playerID}, nil

	case "raise":
		var p struct {
			Amount int `json:"amount"`
		}
		if err := json.Unmarshal(msg.Payload, &p); err != nil || p.Amount <= 0 {
			return game.Action{}, &Error{Code: "missing_field", Message: "raise requires positive amount"}
		}
		return game.Action{Kind: game.Raise, Amount: p.Amount, PlayerID: playerID}, nil

	case "raise_truco":
		var p struct {
			Amount int `json:"amount"`
		}
		if err := json.Unmarshal(msg.Payload, &p); err != nil || p.Amount <= 0 {
			return game.Action{}, &Error{Code: "missing_field", Message: "raise_truco requires positive amount"}
		}
		return game.Action{Kind: game.RaiseTruco, Amount: p.Amount, PlayerID: playerID}, nil

	case "raise_envido":
		var p struct {
			Amount int `json:"amount"`
		}
		if err := json.Unmarshal(msg.Payload, &p); err != nil || p.Amount <= 0 {
			return game.Action{}, &Error{Code: "missing_field", Message: "raise_envido requires positive amount"}
		}
		return game.Action{Kind: game.RaiseEnvido, Amount: p.Amount, PlayerID: playerID}, nil

	case "sit":
		var p struct {
			Seat       game.Seat `json:"seat"`
			PlayerName string    `json:"player_name"`
		}
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return game.Action{}, &Error{Code: "missing_field", Message: "sit requires seat and player_name"}
		}
		return game.Action{Kind: game.Sit, Seat: p.Seat, PlayerName: p.PlayerName, PlayerID: playerID}, nil

	case "restart":
		return game.Action{Kind: game.Restart, PlayerID: playerID}, nil

	case "leave":
		return game.Action{Kind: game.Leave, PlayerID: playerID}, nil

	case "back":
		return game.Action{Kind: game.Back, PlayerID: playerID}, nil

	case "fold":
		return game.Action{Kind: game.Fold, PlayerID: playerID}, nil

	default:
		return game.Action{}, &Error{Code: "unknown_action", Message: fmt.Sprintf("unknown action: %q", msg.Action)}
	}
}

// ParseActionKind converts a wire action string to its ActionKind constant.
func ParseActionKind(s string) (game.ActionKind, bool) {
	switch s {
	case "play_card":
		return game.PlayCard, true
	case "check":
		return game.Check, true
	case "call":
		return game.Call, true
	case "raise":
		return game.Raise, true
	case "fold":
		return game.Fold, true
	case "raise_truco":
		return game.RaiseTruco, true
	case "raise_envido":
		return game.RaiseEnvido, true
	case "sit":
		return game.Sit, true
	default:
		return 0, false
	}
}

// Error is a protocol-level error that becomes an ERROR envelope on the wire.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }
