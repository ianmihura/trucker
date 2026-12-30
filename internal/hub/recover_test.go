package hub

import (
	"context"
	"encoding/json"
	"strings"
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
	send(r, map[game.Seat]string{0: "ana", 2: "beto"}[after.ActorSeat.Seat], `{"action":"fold"}`)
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
	for seat := range game.Seat(2) {
		live, _ := protocol.Project(r.Match, game.At(seat), nil)
		rebuilt, _ := protocol.Project(m, game.At(seat), nil)
		if string(live) != string(rebuilt) {
			t.Errorf("seat %d\nlive    %s\nrebuilt %s", seat, live, rebuilt)
		}
	}
}

// Someone who only watches must not act for a player, or crash the room.
func TestSpectatorCannotAct(t *testing.T) {
	t.Parallel()
	r := NewHub(nil).CreateRoom(RoomConfig{SB: 10, BB: 20, Stack: 1000, Tempo: "slow", Capacity: 2}, false, false)
	defer r.Stop()
	send(r, "ana", `{"action":"sit","payload":{"seat":0}}`)
	send(r, "beto", `{"action":"sit","payload":{"seat":1}}`)
	watcher := join(t, r, "carla")
	names := map[game.Seat]string{0: "ana", 1: "beto"}

	watch := func(state string) protocol.Snapshot {
		t.Helper()
		if !waitFor(t, 2*time.Second, func() bool {
			var env protocol.EnvelopeStateUpdate
			msgs := watcher.received()
			json.Unmarshal(msgs[len(msgs)-1], &env)
			return env.Payload.State == state && env.Payload.ActorSeat.OK
		}) {
			t.Fatalf("never reached %s", state)
		}
		return last(t, watcher)
	}
	tryAll := func(before protocol.Snapshot) {
		t.Helper()
		for _, msg := range []string{`{"action":"fold"}`, `{"action":"call"}`, `{"action":"check"}`, `{"action":"raise_truco","payload":{"amount":50}}`} {
			n := len(watcher.received())
			send(r, "carla", msg)
			if !waitFor(t, 2*time.Second, func() bool { return len(watcher.received()) >= n+2 }) {
				t.Fatalf("no answer to %s", msg)
			}
			if got := watcher.received()[n]; !strings.Contains(string(got), "no estás sentado") {
				t.Errorf("%s got %s", msg, got)
			}
			if after := last(t, watcher); after.ActorSeat != before.ActorSeat || after.Pots != before.Pots || after.State != before.State {
				t.Errorf("%s changed the game", msg)
			}
		}
	}

	betting := watch("TrucoBetting")
	tryAll(betting)
	send(r, names[betting.ActorSeat.Seat], `{"action":"call"}`)
	send(r, names[1-betting.ActorSeat.Seat], `{"action":"check"}`)
	tryAll(watch("Playing"))
}
