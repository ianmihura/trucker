package hub

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"trucker/internal/game"
)

type Replay struct {
	RoomID    string         `json:"room_id"`
	Timestamp time.Time      `json:"timestamp"`
	History   []game.Action  `json:"history"`
	FinalPots map[string]int `json:"final_pots"`
}

func SaveReplay(roomID string, history []game.Action, events []game.Event) error {
	dir := filepath.Join("replays", roomID)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	// Pot values are zeroed on the Match by the time broadcast fires;
	// reconstruct totals from EvPotAwarded events in the settled hand's event list.
	var totalAwarded int
	for _, ev := range events {
		if ev.Kind == game.EvPotAwarded {
			totalAwarded += ev.Amount
		}
	}

	replay := Replay{
		RoomID:    roomID,
		Timestamp: time.Now(),
		History:   history,
		FinalPots: map[string]int{
			"total": totalAwarded,
		},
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
