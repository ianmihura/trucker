package hub

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"trucker/internal/game"
)

// stubAgent simulates a PlayerAgent without a real WS connection.
type stubAgent struct {
	PlayerID string
	Send     chan []byte
	recv     []json.RawMessage
	mu       sync.Mutex
	done     chan struct{}
}

func newStubAgent(playerID string) *stubAgent {
	return &stubAgent{
		PlayerID: playerID,
		Send:     make(chan []byte, 16),
		done:     make(chan struct{}),
	}
}

func (s *stubAgent) start(room *Room) {
	go func() {
		for {
			select {
			case msg := <-s.Send:
				s.mu.Lock()
				s.recv = append(s.recv, msg)
				s.mu.Unlock()
			case <-s.done:
				return
			}
		}
	}()
	room.AddAgent(&PlayerAgent{PlayerID: s.PlayerID, Send: s.Send})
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
		id := game.PlayerIDString(i) // "0", "1", ...
		ps[i] = &game.PlayerState{
			ID:    id,
			Name:  "P" + string(rune('A'+i)),
			Seat:  uint8(i),
			Chips: 1000,
		}
	}
	return ps
}

// TestRoomBroadcast verifies that each agent receives a snapshot on connect
// (delivered via the register path after Run starts the first hand).
func TestRoomBroadcast(t *testing.T) {
	players := makePlayers(2)
	r := NewRoom(players, 10, 20, 1000, "standard")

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
	r := NewRoom(players, 10, 20, 1000, "standard")

	go r.Run()
	defer r.Stop()

	a1 := newStubAgent("0")
	a1.start(r)
	time.Sleep(50 * time.Millisecond) // let a1 receive its initial snapshot
	a1.stop()

	// Reconnect: new agent for the same player ID.
	a2 := newStubAgent("0")
	a2.start(r) // room goroutine closes a1.Send and snapshots a2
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
	r := NewRoom(players, 10, 20, 1000, "standard")

	go r.Run()
	defer r.Stop()

	slow := &stubAgent{PlayerID: "0", Send: make(chan []byte, 1), done: make(chan struct{})}
	fast := newStubAgent("1")
	slow.start(r) // snapshot fills slow's buffer (size 1)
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
