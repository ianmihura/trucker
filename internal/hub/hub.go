package hub

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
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
	Players     string // names of the seated players
	MaxPlayers  int
	Stage       string
	SB          int
	BB          int
	WithMuestra bool
	NoFlor      bool
}

// VariantLabel is the variant as shown to players.
func (s RoomSummary) VariantLabel() string {
	switch {
	case s.WithMuestra:
		return "Con muestra (variante uruguaya)"
	case s.NoFlor:
		return "Sin muestra y sin flor"
	default:
		return "Sin muestra"
	}
}

// StackLabel is the starting stack as shown to players.
func (s RoomSummary) StackLabel() string {
	return fmt.Sprintf("%d (%d ciegas)", s.Stack, s.Stack/s.BB)
}

// BlindsLabel is the blinds and their pace as shown to players.
func (s RoomSummary) BlindsLabel() string {
	pace := "suben cada 15 min"
	switch s.Tempo {
	case "fast":
		pace = "suben cada 5 min"
	case "slow":
		pace = "no suben"
	}
	return fmt.Sprintf("%d/%d, %s", s.SB, s.BB, pace)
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

func (h *Hub) CreateRoom(cfg RoomConfig, withMuestra, noFlor bool) *Room {
	players := make([]*game.PlayerState, min(max(cfg.Capacity, 2), game.MaxPlayers))
	r := NewRoom(cfg.Name, players, cfg.SB, cfg.BB, cfg.Stack, cfg.Tempo, withMuestra)
	r.Match.NoFlor = noFlor
	r.botAggression = cfg.BotAggression
	r.updateSummary()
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
	// Newest first, so the lobby keeps its order between refreshes.
	slices.SortFunc(out, func(a, b RoomSummary) int { return strings.Compare(b.ID, a.ID) })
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
