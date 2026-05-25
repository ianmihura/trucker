package hub

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"trucker/internal/game"
)

// ReplayEvent is a trimmed projection of game.Event that keeps only the fields
// needed to reconstruct what happened in a hand for replay purposes.
type ReplayEvent struct {
	Kind      game.EventKind `json:"kind"`
	Seat      uint8          `json:"seat"`
	Amount    int            `json:"amount,omitempty"`     // EvRaised, EvCalled, EvEnvidoOpened, EvPotAwarded
	Score     *game.EnvidoScore `json:"score,omitempty"`    // EvAnnounced
	Winners   []uint8        `json:"winners,omitempty"`    // EvHandWon, EvTrickWon
	Cards     []game.Card    `json:"cards,omitempty"`      // EvEnvidoReveal
	EnvidoCtx bool           `json:"envido_ctx,omitempty"` // distinguishes envido vs truco pot/bet
}

type Replay struct {
	RoomID    string         `json:"room_id"`
	Timestamp time.Time      `json:"timestamp"`
	History   []game.Action  `json:"history"`      // every player action across the match
	Events    []ReplayEvent  `json:"events"`       // outcome events for the settled hand
	FinalPots map[string]int `json:"final_pots"`   // total awarded, broken down by pot kind
	Payouts   map[uint8]int  `json:"payouts"`      // chips awarded per seat this hand
}

// keepEvent reports whether an event carries information needed to recreate
// the real game: payouts, envido declarations, truco raises/bets, and folds.
// Bookkeeping events (phase changes, turn advances, dealt, sat, blinds, etc.)
// are dropped — they are deterministic consequences of the action History.
func keepEvent(kind game.EventKind) bool {
	switch kind {
	case game.EvFolded,
		game.EvRaised,
		game.EvCalled,
		game.EvEnvidoOpened,
		game.EvAnnounced,
		game.EvEnvidoReveal,
		game.EvTrickWon,
		game.EvHandWon,
		game.EvPotAwarded:
		return true
	}
	return false
}

func SaveReplay(roomID string, history []game.Action, events []game.Event) error {
	dir := filepath.Join("replays", roomID)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	trimmed := make([]ReplayEvent, 0, len(events))
	payouts := make(map[uint8]int)
	var totalTruco, totalEnvido int

	for _, ev := range events {
		if !keepEvent(ev.Kind) {
			continue
		}
		re := ReplayEvent{
			Kind:      ev.Kind,
			Seat:      ev.Seat,
			Amount:    ev.Amount,
			Winners:   ev.Winners,
			Cards:     ev.Cards,
			EnvidoCtx: ev.EnvidoCtx,
		}
		if ev.Score.Kind != game.EnvidoKindUndeclared {
			s := ev.Score
			re.Score = &s
		}
		trimmed = append(trimmed, re)
		if ev.Kind == game.EvPotAwarded {
			payouts[ev.Seat] += ev.Amount
			if ev.EnvidoCtx {
				totalEnvido += ev.Amount
			} else {
				totalTruco += ev.Amount
			}
		}
	}

	replay := Replay{
		RoomID:    roomID,
		Timestamp: time.Now(),
		History:   history,
		Events:    trimmed,
		FinalPots: map[string]int{
			"total":  totalTruco + totalEnvido,
			"truco":  totalTruco,
			"envido": totalEnvido,
		},
		Payouts: payouts,
	}

	filename := fmt.Sprintf("%d.json", replay.Timestamp.Unix())
	path := filepath.Join(dir, filename)

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	return json.NewEncoder(f).Encode(replay)
}
