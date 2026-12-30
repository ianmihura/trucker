package hub

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"trucker/internal/game"
	"trucker/internal/protocol"
	"trucker/internal/storetest"
)

func last(t *testing.T, a *stubAgent) protocol.Snapshot {
	t.Helper()
	msgs := a.received()
	if len(msgs) == 0 {
		t.Fatal("no messages")
	}
	var env protocol.EnvelopeStateUpdate
	if err := json.Unmarshal(msgs[len(msgs)-1], &env); err != nil {
		t.Fatal(err)
	}
	return env.Payload
}

// join adds an observer and waits for its first snapshot.
func join(t *testing.T, r *Room, id string) *stubAgent {
	t.Helper()
	a := newStubAgent(id)
	a.start(r)
	if !waitFor(t, 2*time.Second, func() bool { return len(a.received()) > 0 }) {
		t.Fatal("no messages")
	}
	return a
}

func send(r *Room, player, msg string) {
	r.Inbox <- InboundMessage{Kind: MsgPlayerAction, PlayerID: player, PlayerName: player, Payload: []byte(msg)}
}

// A game goes on after a restart, with the same cards and chips.
func TestRoomSurvivesRestart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url := storetest.URL(t)

	st := storetest.OpenURL(t, url)
	h := NewHub(st)
	r := h.CreateRoom(RoomConfig{Name: "Mesa", SB: 10, BB: 20, Stack: 1000, Tempo: "slow", Capacity: 3}, true, false)
	send(r, "ana", `{"action":"sit","payload":{"seat":0}}`)
	send(r, "beto", `{"action":"sit","payload":{"seat":2}}`)
	waitFor(t, 2*time.Second, func() bool { s, _ := h.RoomSummary(r.ID); return s.PlayerCount == 2 })
	ana := join(t, r, "ana")
	before := last(t, ana)
	h.Stop()
	st.Close(ctx)

	st = storetest.OpenURL(t, url)
	h = NewHub(st)
	defer h.Stop()
	if err := h.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	r = h.rooms[r.ID]
	if r == nil || r.Name != "Mesa" || r.Tempo != "slow" {
		t.Fatalf("recovered %+v", r)
	}
	ana = join(t, r, "ana")
	after := last(t, ana)
	before.Deadline, after.Deadline = "", ""
	a, _ := json.Marshal(before)
	b, _ := json.Marshal(after)
	if string(a) != string(b) {
		t.Fatalf("before %s\nafter  %s", a, b)
	}

	// Fold: the hand ends. A restart now must still deal the next one.
	send(r, map[uint8]string{0: "ana", 2: "beto"}[after.ActorSeat], `{"action":"fold"}`)
	if !waitFor(t, 2*time.Second, func() bool { return last(t, ana).Stage == "Settled" }) {
		t.Fatal("the hand did not end")
	}
	h.Stop()
	st.Close(ctx)

	h = NewHub(storetest.OpenURL(t, url))
	defer h.Stop()
	if err := h.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	ana = join(t, h.rooms[r.ID], "ana")
	if !waitFor(t, 8*time.Second, func() bool { return hasEventKind(ana.received(), "NewHandStarted") }) {
		t.Fatal("no new hand after the restart")
	}
}

// Bots come back and play, and the log still rebuilds the match.
func TestBotsSurviveRestart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url := storetest.URL(t)

	st := storetest.OpenURL(t, url)
	h := NewHub(st)
	r := h.CreateRoom(RoomConfig{Name: "Bots", SB: 10, BB: 20, Stack: 1000, Tempo: "standard", Capacity: 2}, true, false)
	h.SpawnBots(r.ID, 2, "random")
	if !waitFor(t, 5*time.Second, func() bool { s, _ := h.RoomSummary(r.ID); return s.PlayerCount == 2 }) {
		t.Fatal("the bots did not sit")
	}
	h.Stop()
	st.Close(ctx)

	st = storetest.OpenURL(t, url)
	h = NewHub(st)
	if err := h.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	r = h.rooms[r.ID]
	obs := join(t, r, "observer")
	// Turns last 30 seconds, so only a live bot can move this soon.
	if !waitFor(t, 15*time.Second, func() bool { return len(obs.received()) >= 4 }) {
		t.Fatal("the bots do not play")
	}
	h.Stop()
	st.Close(ctx)

	events, err := storetest.OpenURL(t, url).Events(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	m, err := game.FromLog(events)
	if err != nil {
		t.Fatal(err)
	}
	m.Deadline = r.Match.Deadline
	for seat := range uint8(2) {
		live, _ := protocol.Project(r.Match, seat, nil)
		rebuilt, _ := protocol.Project(m, seat, nil)
		if string(live) != string(rebuilt) {
			t.Errorf("seat %d\nlive    %s\nrebuilt %s", seat, live, rebuilt)
		}
	}
}
