package protocol_test

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"testing"

	"trucker/internal/game"
	"trucker/internal/protocol"
)

// newMatch returns a 3-player match with a deterministic shuffle and a dealt first hand.
func newMatch(t *testing.T) *game.Match {
	t.Helper()
	players := make([]*game.PlayerState, 4)
	players[0] = &game.PlayerState{ID: "p0", Name: "Alice", Seat: 0, Chips: 1000}
	players[1] = &game.PlayerState{ID: "p1", Name: "Bob", Seat: 1, Chips: 1000}
	players[2] = &game.PlayerState{ID: "p2", Name: "Cara", Seat: 2, Chips: 1000}
	
	m := game.NewMatch(players, 10, 20, 1000, false, rand.New(rand.NewPCG(42, 0)))
	m.StartHand()
	return m
}

// decode unmarshals the projection into a generic map for field inspection.
func decode(t *testing.T, raw []byte) map[string]interface{} {
	t.Helper()
	var v map[string]interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("unmarshal failed: %v\n%s", err, raw)
	}
	return v
}

func getPayload(t *testing.T, env map[string]interface{}) map[string]interface{} {
	t.Helper()
	p, ok := env["payload"].(map[string]interface{})
	if !ok {
		t.Fatalf("missing or invalid payload: %v", env)
	}
	return p
}

// TestTopLevelEnvelope checks the message type field and payload structure.
func TestTopLevelEnvelope(t *testing.T) {
	m := newMatch(t)
	raw, err := protocol.Project(m, game.At(0), nil)
	if err != nil {
		t.Fatalf("Project: %v", err)
	}
	env := decode(t, raw)
	if env["type"] != "STATE_UPDATE" {
		t.Errorf("want type=STATE_UPDATE, got %v", env["type"])
	}
	
	payload := getPayload(t, env)
	requiredKeys := []string{
		"match_id", "stage", "state", "actor_seat", "pots", 
		"your_seat", "seats", "valid_actions", "events", "sb", "bb",
	}
	for _, key := range requiredKeys {
		if _, ok := payload[key]; !ok {
			t.Errorf("missing required key %q in payload", key)
		}
	}
}

// TestRedactionOpponentHand verifies opponent hands never appear in any seat's projection.
func TestRedactionOpponentHand(t *testing.T) {
	m := newMatch(t)
	for viewerSeat := game.Seat(0); viewerSeat < 3; viewerSeat++ {
		raw, err := protocol.Project(m, game.At(viewerSeat), nil)
		if err != nil {
			t.Fatalf("seat %d: Project: %v", viewerSeat, err)
		}
		for opSeat := game.Seat(0); opSeat < 3; opSeat++ {
			if opSeat == viewerSeat {
				continue
			}
			for _, card := range m.Players[opSeat].Hand {
				cardJSON, _ := json.Marshal(card)
				if bytes.Contains(raw, cardJSON) {
					t.Errorf("seat %d projection leaks seat %d's hidden card %v",
						viewerSeat, opSeat, card)
				}
			}
		}
	}
}

// TestSelfViewHand verifies the viewer's own hand is fully present in their SeatView.
func TestSelfViewHand(t *testing.T) {
	m := newMatch(t)
	for seat := game.Seat(0); seat < 3; seat++ {
		raw, _ := protocol.Project(m, game.At(seat), nil)
		env := decode(t, raw)
		payload := getPayload(t, env)
		seats := payload["seats"].([]interface{})
		
		mySeat := seats[seat].(map[string]interface{})
		hand := mySeat["hand"].([]interface{})
		if got, want := len(hand), len(m.Players[seat].Hand); got != want {
			t.Errorf("seat %d: seats[%d].hand has %d cards, want %d", seat, seat, got, want)
		}
	}
}

// TestOpponentHandCount verifies opponents show card count, not cards.
func TestOpponentHandCount(t *testing.T) {
	m := newMatch(t)
	raw, _ := protocol.Project(m, game.At(0), nil)
	env := decode(t, raw)
	payload := getPayload(t, env)
	seats := payload["seats"].([]interface{})
	
	for i, s := range seats {
		sm := s.(map[string]interface{})
		if !sm["occupied"].(bool) {
			continue
		}
		if i == 0 { // Viewer
			continue
		}
		
		if _, hasHand := sm["hand"]; hasHand {
			t.Errorf("opponent seat %d must not have a hand field", i)
		}
		if _, hasCount := sm["hand_count"]; !hasCount {
			t.Errorf("opponent seat %d must have hand_count", i)
		}
	}
}

// TestEventRedactionDealt verifies EvDealt carries no card data.
func TestEventRedactionDealt(t *testing.T) {
	m := newMatch(t)
	dealt := game.Event{Kind: game.EvDealt, Seat: game.At(0)}
	raw, _ := protocol.Project(m, game.At(0), []game.Event{dealt})

	env := decode(t, raw)
	payload := getPayload(t, env)
	events := payload["events"].([]interface{})
	if len(events) != 1 {
		t.Fatalf("want 1 event, got %d", len(events))
	}
	ev := events[0].(map[string]interface{})
	if ev["kind"] != "Dealt" {
		t.Errorf("want kind=Dealt, got %v", ev["kind"])
	}
	if _, hasCard := ev["card"]; hasCard {
		t.Error("Dealt event must not carry card data")
	}
}

// TestParseSitAction verifies 'sit' parsing with player_name.
func TestParseSitAction(t *testing.T) {
	raw := []byte(`{"action":"sit","payload":{"seat":2, "player_name":"Alice"}}`)
	a, err := protocol.ParseAction(raw, "p0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.Kind != game.Sit || a.Seat != 2 || a.PlayerName != "Alice" {
		t.Errorf("wrong sit action: %+v", a)
	}
}

func TestParseCheckAction(t *testing.T) {
	a, err := protocol.ParseAction([]byte(`{"action":"check"}`), "p0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.Kind != game.Check {
		t.Errorf("want Check, got %v", a.Kind)
	}
}

func TestParsePlayCardAction(t *testing.T) {
	raw := []byte(`{"action":"play_card","payload":{"card":{"rank":1,"suit":"espada"}}}`)
	a, err := protocol.ParseAction(raw, "p0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.Kind != game.PlayCard {
		t.Errorf("want PlayCard, got %v", a.Kind)
	}
	if a.Card == nil || a.Card.Rank != 1 {
		t.Errorf("wrong card: %v", a.Card)
	}
}

// TestEnvidoSeatViewFields verifies that EnvidoFolded, EnvidoCommitted, and EnvidoActed
// are projected correctly to the client.
func TestEnvidoSeatViewFields(t *testing.T) {
	m := newMatch(t)

	// Directly set envido state on a player to test projection.
	m.Players[0].EnvidoFolded = true
	m.Players[1].EnvidoCommitted = 25
	m.Players[1].EnvidoActed = true

	raw, err := protocol.Project(m, game.At(0), nil)
	if err != nil {
		t.Fatalf("Project: %v", err)
	}
	env := decode(t, raw)
	payload := getPayload(t, env)
	seats := payload["seats"].([]interface{})

	seat0 := seats[0].(map[string]interface{})
	if seat0["envido_folded"] != true {
		t.Errorf("seat 0: want envido_folded=true, got %v", seat0["envido_folded"])
	}

	seat1 := seats[1].(map[string]interface{})
	if seat1["envido_committed"] != float64(25) {
		t.Errorf("seat 1: want envido_committed=25, got %v", seat1["envido_committed"])
	}
	if seat1["envido_acted"] != true {
		t.Errorf("seat 1: want envido_acted=true, got %v", seat1["envido_acted"])
	}

	// Seat 2 has zero/false values — omitempty should suppress them.
	seat2 := seats[2].(map[string]interface{})
	if _, ok := seat2["envido_folded"]; ok {
		t.Error("seat 2: envido_folded should be omitted when false")
	}
	if _, ok := seat2["envido_committed"]; ok {
		t.Error("seat 2: envido_committed should be omitted when 0")
	}
	if _, ok := seat2["envido_acted"]; ok {
		t.Error("seat 2: envido_acted should be omitted when false")
	}
}
