package hub

import (
	"encoding/json"
	"fmt"
	"sync/atomic"
	"time"

	"trucker/internal/game"
	"trucker/internal/protocol"
)

const tickerInterval = time.Second

type MsgKind uint8

const (
	MsgPlayerAction MsgKind = iota
	MsgStartNextHand
	MsgResumeEnvido
	MsgRequestState
)

type InboundMessage struct {
	Kind     MsgKind
	PlayerID string
	Payload  []byte
}

type Room struct {
	ID         string
	Match      *game.Match
	agents     map[string]*PlayerAgent // only the room goroutine reads/writes this
	Inbox      chan InboundMessage
	Done       chan struct{}
	register   chan *PlayerAgent // AddAgent sends here; room goroutine owns agent lifecycle
	unregister chan string
	summary    atomic.Value // stores RoomSummary; written by room goroutine, read by ListRooms
}

func NewRoom(players []*game.PlayerState, sb, bb, stack int, tempo string) *Room {
	m := game.NewMatch(players, sb, bb, stack, false, nil)

	// Apply tempo-based timeouts
	switch tempo {
	case "test":
		m.Timeouts[game.StatePlaying] = 3 * time.Second
		m.Timeouts[game.StateTrucoBetting] = 2 * time.Second
		m.Timeouts[game.StateEnvidoBetting] = 2 * time.Second
	case "fast":
		m.Timeouts[game.StatePlaying] = 15 * time.Second
		m.Timeouts[game.StateTrucoBetting] = 10 * time.Second
		m.Timeouts[game.StateEnvidoBetting] = 10 * time.Second
	case "slow":
		m.Timeouts[game.StatePlaying] = 60 * time.Second
		m.Timeouts[game.StateTrucoBetting] = 45 * time.Second
		m.Timeouts[game.StateEnvidoBetting] = 45 * time.Second
	}

	r := &Room{
		ID:         fmt.Sprintf("room-%d", time.Now().UnixNano()),
		Match:      m,
		agents:     make(map[string]*PlayerAgent),
		Inbox:      make(chan InboundMessage, 64),
		Done:       make(chan struct{}),
		register:   make(chan *PlayerAgent),
		unregister: make(chan string),
	}
	r.updateSummary()
	return r
}

func (r *Room) Run() {
	ticker := time.NewTicker(tickerInterval)
	defer ticker.Stop()

	// We wait for players to sit before starting the hand.
	// r.Match.StartHand() will be called when enough players are seated.
	r.updateSummary()

	for {
		select {
		case msg := <-r.Inbox:
			r.handleMessage(msg)

		case agent := <-r.register:
			// Only the room goroutine closes Send channels, so close(old.Send)
			// and any pending sends are always sequential — no race.
			if old, ok := r.agents[agent.PlayerID]; ok {
				close(old.Send) // writePump sees ok=false and exits cleanly
			}
			r.agents[agent.PlayerID] = agent
			r.sendSnapshotTo(agent)

		case pid := <-r.unregister:
			delete(r.agents, pid)

		case <-ticker.C:
			if evs := r.Match.CheckTimers(); len(evs) > 0 {
				r.broadcast(evs)
				r.updateSummary()
			}

		case <-r.Done:
			return
		}
	}
}

func (r *Room) handleMessage(msg InboundMessage) {
	switch msg.Kind {
	case MsgStartNextHand:
		evs := r.Match.StartHand()
		r.broadcast(evs)
		r.updateSummary()
		return
	case MsgResumeEnvido:
		evs := r.Match.ResumeFromEnvido()
		r.broadcast(evs)
		r.updateSummary()
		return
	case MsgRequestState:
		if agent, ok := r.agents[msg.PlayerID]; ok {
			r.sendSnapshotTo(agent)
		}
		return
	}

	// Allow WebSocket clients to request a state snapshot via a player-action
	// message with action "request_state".
	if isRequestState(msg.Payload) {
		if agent, ok := r.agents[msg.PlayerID]; ok {
			r.sendSnapshotTo(agent)
		}
		return
	}

	action, err := protocol.ParseAction(msg.Payload, msg.PlayerID)
	if err != nil {
		r.sendErrorTo(msg.PlayerID, err)
		return
	}
	if action.Kind != game.Sit {
		action.Seat = r.Match.SeatOf(msg.PlayerID)
	}

	evs, err := r.Match.Apply(action)
	if err != nil {
		r.sendErrorTo(msg.PlayerID, err)
		return
	}
	r.broadcast(evs)
	r.updateSummary()
}

func (r *Room) broadcast(events []game.Event) {
	// Check for HandWon to save replay and schedule next hand delay.
	// Pots are already zeroed on Match by settle(); read amounts from EvPotAwarded events.
	for _, ev := range events {
		if ev.Kind == game.EvHandWon {
			SaveReplay(r.ID, r.Match.History[r.Match.HandHistoryStart:], events)
			time.AfterFunc(4*time.Second, func() {
				select {
				case r.Inbox <- InboundMessage{Kind: MsgStartNextHand}:
				case <-r.Done:
				}
			})
			break
		}
	}

	// Check for envido settlement — schedule delayed resume.
	if r.Match.EnvidoSettled && r.Match.StateID == game.StateEnvidoBetting {
		time.AfterFunc(3*time.Second, func() {
			select {
			case r.Inbox <- InboundMessage{Kind: MsgResumeEnvido}:
			case <-r.Done:
			}
		})
	}

	for _, agent := range r.agents {
		seat := r.Match.SeatOf(agent.PlayerID)
		view, err := protocol.Project(r.Match, seat, events)
		if err != nil {
			panic(fmt.Errorf("projection failed for seat %d: %w", seat, err))
		}
		select {
		case agent.Send <- view:
		default: // slow client; next snapshot catches them up
		}
	}
}

// sendSnapshotTo delivers the current match state to a single agent.
// Must be called from the room goroutine.
func (r *Room) sendSnapshotTo(agent *PlayerAgent) {
	seat := r.Match.SeatOf(agent.PlayerID)
	view, err := protocol.Project(r.Match, seat, nil)
	if err != nil {
		panic(fmt.Errorf("snapshot projection failed for seat %d: %w", seat, err))
	}
	select {
	case agent.Send <- view:
	default:
	}
}

// updateSummary refreshes the atomic summary read by ListRooms.
// Must be called from the room goroutine.
func (r *Room) updateSummary() {
	seated := 0
	for _, p := range r.Match.Players {
		if p != nil {
			seated++
		}
	}
	r.summary.Store(RoomSummary{
		ID:          r.ID,
		PlayerCount: seated,
		MaxPlayers:  len(r.Match.Players),
		Stage:       r.Match.Stage.String(),
		SB:          r.Match.SB,
		BB:          r.Match.BB,
	})
}

func (r *Room) sendErrorTo(playerID string, err error) {
	agent, ok := r.agents[playerID]
	if !ok {
		return
	}
	msg := protocol.EncodeError("invalid_action", err.Error())
	select {
	case agent.Send <- msg:
	default:
	}
	// Give the agent the current state so it can recover immediately
	// instead of waiting for the next broadcast (which may never come
	// after a rejected action).
	r.sendSnapshotTo(agent)
}

// AddAgent registers a new (or reconnecting) agent. Blocks until the room
// goroutine processes the registration so the agent immediately gets a snapshot.
// Returns early if the room has stopped.
func (r *Room) AddAgent(agent *PlayerAgent) {
	select {
	case r.register <- agent:
	case <-r.Done:
	}
}

// RemoveAgent marks the player as disconnected without touching Match.
// The player's chair and chips remain intact; the turn timer decides next steps.
func (r *Room) RemoveAgent(playerID string) {
	select {
	case r.unregister <- playerID:
	case <-r.Done:
	}
}

func (r *Room) Stop() {
	close(r.Done)
}

// isRequestState checks whether a raw player-action payload is a request for
// the current match state (used by WebSocket clients to recover from desync).
func isRequestState(payload []byte) bool {
	var msg struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal(payload, &msg); err != nil {
		return false
	}
	return msg.Action == "request_state"
}
