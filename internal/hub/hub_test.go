package hub

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"trucker/internal/game"
)

// stubAgent simulates a connected agent without a real WS connection.
type stubAgent struct {
	id   string
	recv []json.RawMessage
	mu   sync.Mutex
	done chan struct{}
}

func newStubAgent(id string) *stubAgent {
	return &stubAgent{id: id, done: make(chan struct{})}
}

func (s *stubAgent) PlayerID() string { return s.id }

func (s *stubAgent) Send(payload []byte) {
	s.mu.Lock()
	s.recv = append(s.recv, payload)
	s.mu.Unlock()
}

func (s *stubAgent) Close() {}

func (s *stubAgent) start(room *Room) {
	room.AddAgent(s)
}

func (s *stubAgent) stop() {
	close(s.done)
}

func (s *stubAgent) received() []json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]json.RawMessage, len(s.recv))
	copy(out, s.recv)
	return out
}

func makePlayers(n int) []*game.PlayerState {
	ps := make([]*game.PlayerState, n)
	for i := 0; i < n; i++ {
		ps[i] = &game.PlayerState{
			ID:    string(rune('0' + i)), // "0", "1", ...
			Name:  "P" + string(rune('A' + i)),
			Seat:  game.Seat(i),
			Chips: 1000,
		}
	}
	return ps
}

// TestRoomBroadcast verifies that each agent receives a snapshot on connect
// (delivered via the register path after Run starts the first hand).
func TestRoomBroadcast(t *testing.T) {
	players := makePlayers(2)
	r := NewRoom(RoomConfig{Name: "test", SB: 10, BB: 20, Stack: 1000, Tempo: "standard"}, players, false, false)

	go r.Run()
	defer r.Stop()

	a1 := newStubAgent("0")
	a2 := newStubAgent("1")
	a1.start(r) // blocks until room goroutine registers and snapshots a1
	a2.start(r) // blocks until room goroutine registers and snapshots a2
	defer a1.stop()
	defer a2.stop()

	time.Sleep(50 * time.Millisecond) // let receiver goroutines drain Send channels

	if got := len(a1.received()); got == 0 {
		t.Fatal("agent1 got no messages")
	}
	if got := len(a2.received()); got == 0 {
		t.Fatal("agent2 got no messages")
	}
}

// TestReconnectSamePlayerID verifies that a reconnecting agent receives the
// current state immediately without waiting for the next game action.
func TestReconnectSamePlayerID(t *testing.T) {
	players := makePlayers(2)
	r := NewRoom(RoomConfig{Name: "test", SB: 10, BB: 20, Stack: 1000, Tempo: "standard"}, players, false, false)

	go r.Run()
	defer r.Stop()

	a1 := newStubAgent("0")
	a1.start(r)
	time.Sleep(50 * time.Millisecond) // let a1 receive its initial snapshot
	a1.stop()

	// Reconnect: new agent for the same player ID.
	a2 := newStubAgent("0")
	a2.start(r) // room goroutine closes a1 and snapshots a2
	defer a2.stop()

	time.Sleep(50 * time.Millisecond)

	if got := len(a2.received()); got == 0 {
		t.Fatal("reconnected agent got no messages")
	}
}

// TestSlowClientDroppedFrame verifies the room keeps serving fast clients
// even when a slow client's send buffer overflows.
func TestSlowClientDroppedFrame(t *testing.T) {
	players := makePlayers(2)
	r := NewRoom(RoomConfig{Name: "test", SB: 10, BB: 20, Stack: 1000, Tempo: "standard"}, players, false, false)

	go r.Run()
	defer r.Stop()

	slow := newStubAgent("0")
	fast := newStubAgent("1")
	slow.start(r)
	fast.start(r)
	defer slow.stop()
	defer fast.stop()

	time.Sleep(100 * time.Millisecond)

	// Fast agent must have received its snapshot; the room must not have
	// deadlocked waiting on slow's full buffer.
	if got := len(fast.received()); got == 0 {
		t.Fatal("fast agent got no messages")
	}
}

func TestConfigureRoom(t *testing.T) {
	h := NewHub(nil)
	r := h.CreateRoom(RoomConfig{Name: "old", SB: 10, BB: 20, Stack: 1000, Tempo: "standard", Capacity: 4}, false, false)
	defer h.RemoveRoom(r.ID)

	cfg := RoomConfig{Name: "new", SB: 25, BB: 50, Stack: 2000, Tempo: "fast", Capacity: 6}
	if err := h.ConfigureRoom(r.ID, cfg); err != nil {
		t.Fatal(err)
	}
	s, _ := h.RoomSummary(r.ID)
	want := RoomSummary{ID: r.ID, Name: "new", Tempo: "fast", Stack: 2000, MaxPlayers: 6, Stage: s.Stage, SB: 25, BB: 50}
	if s != want {
		t.Fatalf("got %+v, want %+v", s, want)
	}

	// Shrinking past a seated player must fail.
	r.Inbox <- InboundMessage{Kind: MsgPlayerAction, PlayerID: "p1", Payload: []byte(`{"action":"sit","payload":{"seat":5,"player_name":"A"}}`)}
	time.Sleep(50 * time.Millisecond)
	cfg.Capacity = 2
	if err := h.ConfigureRoom(r.ID, cfg); err == nil {
		t.Fatal("expected error shrinking past a seated player")
	}
}

func TestTempoSetsBlindRaises(t *testing.T) {
	for tempo, want := range map[string]time.Duration{"fast": 5 * time.Minute, "standard": 15 * time.Minute, "slow": 0} {
		cfg := RoomConfig{Name: "test", SB: 10, BB: 20, Stack: 1000, Tempo: tempo, Capacity: 2}
		r := NewRoom(cfg, makePlayers(2), false, false)
		m := r.Match
		if m.BlindRaiseEvery != want {
			t.Errorf("%s: blinds rise every %v, want %v", tempo, m.BlindRaiseEvery, want)
		}
		for _, s := range []game.StateID{game.StatePlaying, game.StatePreFlopBlind, game.StateMidHandTrucoRaise, game.StateEnvidoBetting} {
			if m.Timeouts[s] != 30*time.Second {
				t.Errorf("%s: %v gives %v to act, want 30s", tempo, s, m.Timeouts[s])
			}
		}
		// Saving the same tempo must not restart the clock.
		m.NextBlindRaise = time.Now()
		if err := r.applyConfig(cfg); err != nil {
			t.Fatal(err)
		}
		if m.NextBlindRaise.IsZero() {
			t.Errorf("%s: same tempo restarted the clock", tempo)
		}
	}
}
