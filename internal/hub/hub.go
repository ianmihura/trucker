package hub

import (
	"crypto/rand"
	"fmt"
	"sync"

	"github.com/gorilla/websocket"

	"trucker/internal/game"
)

type RoomSummary struct {
	ID          string
	Name        string
	Tempo       string
	Stack       int
	PlayerCount int
	MaxPlayers  int
	Stage       string
	SB          int
	BB          int
	WithMuestra bool
}

// StageLabel is the stage as shown to players.
func (s RoomSummary) StageLabel() string {
	switch s.Stage {
	case "Hand1":
		return "Primera"
	case "Hand2":
		return "Segunda"
	case "Hand3":
		return "Tercera"
	case "Settled":
		return "Fin de ronda"
	default:
		return "Pre-flop"
	}
}

type Hub struct {
	mu    sync.RWMutex
	rooms map[string]*Room
}

func NewHub() *Hub {
	return &Hub{rooms: make(map[string]*Room)}
}

func (h *Hub) CreateRoom(name string, sb, bb, stack int, tempo string, capacity int, withMuestra bool) *Room {
	if capacity < 2 {
		capacity = 2
	} else if capacity > 9 {
		capacity = 9
	}
	players := make([]*game.PlayerState, capacity)
	r := NewRoom(name, players, sb, bb, stack, tempo, withMuestra)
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

func (h *Hub) RoomSummary(roomID string) (RoomSummary, bool) {
	h.mu.RLock()
	r, ok := h.rooms[roomID]
	h.mu.RUnlock()
	if !ok {
		return RoomSummary{}, false
	}
	s, ok := r.summary.Load().(RoomSummary)
	return s, ok
}

func (h *Hub) ConfigureRoom(roomID string, cfg RoomConfig) error {
	h.mu.RLock()
	r, ok := h.rooms[roomID]
	h.mu.RUnlock()
	if !ok {
		return fmt.Errorf("room not found: %s", roomID)
	}
	return r.Configure(cfg)
}

func (h *Hub) RemoveRoom(roomID string) {
	h.mu.Lock()
	r, ok := h.rooms[roomID]
	delete(h.rooms, roomID)
	h.mu.Unlock()
	if ok {
		r.Stop() // ends the room goroutine and its bots
	}
}

// SpawnBots creates count bots with the named brain ("random" picks one per bot).
// Each bot registers as a bare agent and sits itself on first snapshot.
func (h *Hub) SpawnBots(roomID string, count int, brain string) {
	h.spawnBots(roomID, count, 1500, brain) // default think delay
}

func (h *Hub) spawnBots(roomID string, count, thinkMs int, brain string) {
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
		id := "bot-" + suffix
		name := "bot-" + suffix
		ba := newBotAgent(id, name, thinkMs, brainByName(brain), r, uint8(i), 8)
		r.AddAgent(ba)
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
