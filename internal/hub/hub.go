package hub

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/gorilla/websocket"

	"trucker/internal/bot"
	"trucker/internal/game"
	"trucker/internal/store"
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
	Store *store.Store // nil in tests that save nothing

	mu      sync.RWMutex
	rooms   map[string]*Room
	running sync.WaitGroup // room goroutines
}

func NewHub(s *store.Store) *Hub {
	return &Hub{Store: s, rooms: make(map[string]*Room)}
}

func (h *Hub) CreateRoom(cfg RoomConfig, withMuestra, noFlor bool) *Room {
	players := make([]*game.PlayerState, min(max(cfg.Capacity, 2), game.MaxPlayers))
	r := NewRoom(cfg, players, withMuestra, noFlor)
	if h.Store != nil {
		r.log = h.Store.NewRoom(store.Room{ID: r.ID, Name: r.Name, Tempo: r.Tempo, BotAggression: r.botAggression},
			func() { h.dropRoom(r.ID) })
	}
	h.start(r)
	return r
}

func (h *Hub) start(r *Room) {
	h.mu.Lock()
	h.rooms[r.ID] = r
	h.mu.Unlock()
	h.running.Go(r.Run)
}

// Recover brings back the rooms that were open when the last server stopped.
func (h *Hub) Recover(ctx context.Context) error {
	infos, err := h.Store.ClaimRooms(ctx)
	if err != nil {
		return err
	}
	for _, info := range infos {
		events, err := h.Store.Events(ctx, info.ID)
		if err != nil {
			return err
		}
		m, err := game.FromLog(events)
		if err != nil || len(events) == 0 {
			slog.Error("room not recovered", "room", info.ID, "events", len(events), "error", err)
			continue
		}
		r := newRoom(info, m)
		r.log = h.Store.OpenLog(r.ID, len(events), func() { h.dropRoom(r.ID) })
		// Read the players first: the match belongs to the room goroutine after start.
		var bots []*BotAgent
		for _, p := range m.Players {
			if p != nil && !p.Left && strings.HasPrefix(p.ID, botPrefix) {
				bots = append(bots, newBotAgent(p.ID, p.Name, bot.DefaultThinkMs, randomBrain(), r, p.Seat, 8))
			}
		}
		h.start(r)
		for _, b := range bots {
			r.AddAgent(b)
		}
	}
	slog.Info("rooms recovered", "count", len(infos))
	return nil
}

// Stop stops every room. They stay open in the database.
func (h *Hub) Stop() {
	h.mu.Lock()
	for id, r := range h.rooms {
		delete(h.rooms, id)
		r.Stop()
	}
	h.mu.Unlock()
	h.running.Wait()
}

func (h *Hub) JoinRoom(roomID, playerID, playerName string, conn *websocket.Conn) error {
	h.mu.RLock()
	r, ok := h.rooms[roomID]
	h.mu.RUnlock()
	if !ok {
		return fmt.Errorf("room not found: %s", roomID)
	}
	agent := NewAgent(playerID, playerName, conn)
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

// RemoveRoom closes a room for good.
func (h *Hub) RemoveRoom(roomID string) { h.stopRoom(roomID, true) }

// dropRoom stops a room that another server runs now.
func (h *Hub) dropRoom(roomID string) { h.stopRoom(roomID, false) }

func (h *Hub) stopRoom(roomID string, closed bool) {
	h.mu.Lock()
	r, ok := h.rooms[roomID]
	delete(h.rooms, roomID)
	h.mu.Unlock()
	if ok {
		r.closed = closed
		r.Stop() // ends the room goroutine and its bots
	}
}

// SpawnBots creates count bots with the named brain ("random" picks one per bot).
// Each bot registers as a bare agent and sits itself on first snapshot.
func (h *Hub) SpawnBots(roomID string, count int, brain string) {
	h.spawnBots(roomID, count, bot.DefaultThinkMs, brain)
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
		id := botPrefix + suffix
		name := "bot-" + suffix
		ba := newBotAgent(id, name, thinkMs, brainByName(brain), r, game.Seat(i), 8)
		r.AddAgent(ba)
	}
}

// botPrefix starts the player ID of every bot. User IDs are UUIDs.
const botPrefix = "bot-"

func botSuffix() string {
	const chars = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 5)
	rand.Read(b)
	for i := range b {
		b[i] = chars[int(b[i])%len(chars)]
	}
	return string(b)
}
