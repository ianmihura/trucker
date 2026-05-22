package hub

import (
	"crypto/rand"
	"fmt"
	mrand "math/rand/v2"
	"sync"

	"github.com/gorilla/websocket"

	"trucker/internal/bot"
	"trucker/internal/game"
)

type RoomSummary struct {
	ID          string
	PlayerCount int
	MaxPlayers  int
	Stage       string
	SB          int
	BB          int
}

type Hub struct {
	mu    sync.RWMutex
	rooms map[string]*Room
}

func NewHub() *Hub {
	return &Hub{rooms: make(map[string]*Room)}
}

func (h *Hub) CreateRoom(name string, sb, bb, stack int, tempo string, capacity int) *Room {
	if capacity < 2 {
		capacity = 2
	} else if capacity > 9 {
		capacity = 9
	}
	players := make([]*game.PlayerState, capacity)
	r := NewRoom(players, sb, bb, stack, tempo)
	h.mu.Lock()
	h.rooms[r.ID] = r
	h.mu.Unlock()
	go r.Run()
	return r
}

func (h *Hub) JoinRoom(roomID, playerID string, conn *websocket.Conn) error {
	h.mu.RLock()
	r, ok := h.rooms[roomID]
	h.mu.RUnlock()
	if !ok {
		return fmt.Errorf("room not found: %s", roomID)
	}
	agent := NewAgent(playerID, conn)
	r.AddAgent(agent)
	go agent.ReadPump(r)
	go agent.WritePump()
	return nil
}

func (h *Hub) ListRooms() []RoomSummary {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]RoomSummary, 0, len(h.rooms))
	for _, r := range h.rooms {
		if s, ok := r.summary.Load().(RoomSummary); ok {
			out = append(out, s)
		}
	}
	return out
}

func (h *Hub) RemoveRoom(roomID string) {
	h.mu.Lock()
	delete(h.rooms, roomID)
	h.mu.Unlock()
}

// SpawnBots creates count semi-optimal bots for the given room. Each bot
// registers as a bare agent and sits itself on first snapshot.
func (h *Hub) SpawnBots(roomID string, count int) {
	h.spawnBots(roomID, count, bot.DefaultThinkMs)
}

func (h *Hub) spawnBots(roomID string, count, thinkMs int) {
	if count <= 0 {
		return
	}
	h.mu.RLock()
	r, ok := h.rooms[roomID]
	h.mu.RUnlock()
	if !ok {
		return
	}

	for i := 0; i < count; i++ {
		suffix := botSuffix()
		name := "bot-" + suffix
		playerID := "bot-" + suffix
		send := make(chan []byte, 8)
		agent := &PlayerAgent{PlayerID: playerID, Send: send}
		r.AddAgent(agent)

		brain := randomBrain()

		// Capture loop variables explicitly to avoid closure aliasing.
		pid := playerID
		sendFn := func(payload []byte) {
			select {
			case r.Inbox <- InboundMessage{Kind: MsgPlayerAction, PlayerID: pid, Payload: payload}:
			case <-r.Done:
			}
		}
		requestStateFn := func() {
			select {
			case r.Inbox <- InboundMessage{Kind: MsgRequestState, PlayerID: pid}:
			case <-r.Done:
			}
		}

		b := bot.NewBot(name, thinkMs, brain, sendFn, send, r.Done, uint8(i), requestStateFn)
		b.PlayerID = pid
		go b.Run()
	}
}

func randomBrain() bot.Brain {
	switch mrand.IntN(4) {
	case 0:
		return bot.SmartBrain{}
	case 1:
		return bot.SemiOptimalBrain{}
	case 2:
		return bot.SemiOptimalBrain{}
	default:
		return bot.BlufferBrain{}
	}
}

func botSuffix() string {
	const chars = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 5)
	rand.Read(b)
	for i := range b {
		b[i] = chars[int(b[i])%len(chars)]
	}
	return string(b)
}
