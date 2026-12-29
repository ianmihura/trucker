package hub

import (
	"encoding/json"
	"fmt"
	"strings"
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
)

type InboundMessage struct {
	Kind     MsgKind
	PlayerID string
	Payload  []byte
}

type Room struct {
	ID         string
	Name       string // owned by the room goroutine after Run starts
	Tempo      string // owned by the room goroutine after Run starts
	Match      *game.Match
	agents     map[string]Agent // only the room goroutine reads/writes this
	Inbox      chan InboundMessage
	Done       chan struct{}
	register   chan Agent // AddAgent sends here; room goroutine owns agent lifecycle
	unregister chan Agent
	configure  chan configureReq
	botAggression float64 // set before Run; see bot.Bot.Aggression
	summary    atomic.Value // stores RoomSummary; written by room goroutine, read by ListRooms
}

// RoomConfig holds the settings an admin can change on a live room.
type RoomConfig struct {
	Name     string
	SB, BB   int
	Stack    int
	Tempo    string
	Capacity int

	BotAggression float64 // used on creation only
}

type configureReq struct {
	cfg   RoomConfig
	reply chan error
}

func NewRoom(name string, players []*game.PlayerState, sb, bb, stack int, tempo string, withMuestra bool) *Room {
	m := game.NewMatch(players, sb, bb, stack, withMuestra, nil)
	applyTempo(m, tempo)

	r := &Room{
		ID:         fmt.Sprintf("room-%d", time.Now().UnixNano()),
		Name:       name,
		Tempo:      tempo,
		Match:      m,
		agents:     make(map[string]Agent),
		Inbox:      make(chan InboundMessage, 64),
		Done:       make(chan struct{}),
		register:   make(chan Agent),
		unregister: make(chan Agent),
		configure:  make(chan configureReq),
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
			if old, ok := r.agents[agent.PlayerID()]; ok {
				old.Close()
			}
			r.agents[agent.PlayerID()] = agent
			r.sendSnapshotTo(agent)

		case agent := <-r.unregister:
			// A reconnect replaces the agent; the old connection's exit must
			// not remove the new one.
			if r.agents[agent.PlayerID()] == agent {
				delete(r.agents, agent.PlayerID())
			}

		case req := <-r.configure:
			err := r.applyConfig(req.cfg)
			if err == nil {
				for _, a := range r.agents {
					r.sendSnapshotTo(a)
				}
				r.updateSummary()
			}
			req.reply <- err // last, so the caller reads the new summary

		case <-ticker.C:
			if evs := r.Match.CheckTimers(); len(evs) > 0 {
				r.broadcast(evs)
				r.updateSummary()
			}
			if evs, ok := r.Match.TickEnvidoReveal(); ok {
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
		if r.Match.Stage != game.Settled {
			return // everyone left, and the table was cleared
		}
		evs := r.Match.StartHand()
		r.broadcast(evs)
		r.updateSummary()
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

	wasAway := r.Match.Back(msg.PlayerID)
	var evs []game.Event
	switch action.Kind {
	case game.Back:
		if !wasAway {
			return
		}
	case game.Leave:
		evs = r.Match.Leave(msg.PlayerID)
	case game.Restart:
		// Everyone gets the notice with this button. The first click counts.
		if !r.Match.Restart() {
			return
		}
	default:
		evs, err = r.Match.Apply(action)
	}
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
			if r.Match.StateID == game.StateEnd {
				break
			}
			time.AfterFunc(4*time.Second, func() {
				select {
				case r.Inbox <- InboundMessage{Kind: MsgStartNextHand}:
				case <-r.Done:
				}
			})
			break
		}
	}

	for _, agent := range r.agents {
		seat := r.Match.SeatOf(agent.PlayerID())
		view, err := protocol.Project(r.Match, seat, events)
		if err != nil {
			panic(fmt.Errorf("projection failed for seat %d: %w", seat, err))
		}
		agent.Send(view)
	}
}

// sendSnapshotTo delivers the current match state to a single agent.
// Must be called from the room goroutine.
func (r *Room) sendSnapshotTo(agent Agent) {
	seat := r.Match.SeatOf(agent.PlayerID())
	view, err := protocol.Project(r.Match, seat, nil)
	if err != nil {
		panic(fmt.Errorf("snapshot projection failed for seat %d: %w", seat, err))
	}
	agent.Send(view)
}

// updateSummary refreshes the atomic summary read by ListRooms.
// Must be called from the room goroutine.
func (r *Room) updateSummary() {
	var names []string
	for _, p := range r.Match.Players {
		if p != nil && !p.Left {
			names = append(names, p.Name)
		}
	}
	r.summary.Store(RoomSummary{
		ID:          r.ID,
		Name:        r.Name,
		Tempo:       r.Tempo,
		Stack:       r.Match.DefaultStack,
		PlayerCount: len(names),
		Players:     strings.Join(names, ", "),
		MaxPlayers:  len(r.Match.Players),
		Stage:       r.Match.Stage.String(),
		SB:          r.Match.SB,
		BB:          r.Match.BB,
		WithMuestra: r.Match.WithMuestra(),
		NoFlor:      r.Match.NoFlor,
	})
}

func (r *Room) sendErrorTo(playerID string, err error) {
	agent, ok := r.agents[playerID]
	if !ok {
		return
	}
	msg := protocol.EncodeError("invalid_action", err.Error())
	agent.Send(msg)
	r.sendSnapshotTo(agent)
}

// AddAgent registers a new (or reconnecting) agent. Blocks until the room
// goroutine processes the registration so the agent immediately gets a snapshot.
// Returns early if the room has stopped.
func (r *Room) AddAgent(agent Agent) {
	select {
	case r.register <- agent:
	case <-r.Done:
	}
}

// RemoveAgent marks the player as disconnected without touching Match.
// The player's chair and chips remain intact; the turn timer decides next steps.
func (r *Room) RemoveAgent(agent Agent) {
	select {
	case r.unregister <- agent:
	case <-r.Done:
	}
}

// Configure changes the room settings. Blocks until the room goroutine applies them.
func (r *Room) Configure(cfg RoomConfig) error {
	req := configureReq{cfg: cfg, reply: make(chan error, 1)}
	select {
	case r.configure <- req:
		return <-req.reply
	case <-r.Done:
		return fmt.Errorf("la sala está cerrada")
	}
}

// applyConfig must be called from the room goroutine. Blinds apply from the
// next hand; stack applies to players who sit later.
func (r *Room) applyConfig(cfg RoomConfig) error {
	m := r.Match
	if cfg.Capacity != len(m.Players) {
		// Per-seat slices are sized at hand start, so resizing mid-hand would break them.
		if m.StateID != game.StateWaiting {
			return fmt.Errorf("los asientos solo se pueden cambiar mientras la sala espera jugadores")
		}
		for i := cfg.Capacity; i < len(m.Players); i++ {
			if m.Players[i] != nil {
				return fmt.Errorf("el asiento %d está ocupado", i+1)
			}
		}
		players := make([]*game.PlayerState, cfg.Capacity)
		copy(players, m.Players)
		m.Players = players
		if int(m.Dealer) >= cfg.Capacity {
			m.Dealer = 0
		}
	}
	r.Name = cfg.Name
	r.Tempo = cfg.Tempo
	// The blinds may have gone up. Saving them unchanged must not move the start.
	if cfg.SB != m.SB || cfg.BB != m.BB {
		m.SB, m.BB = cfg.SB, cfg.BB
		m.StartSB, m.StartBB = cfg.SB, cfg.BB
	}
	m.DefaultStack = cfg.Stack
	applyTempo(m, cfg.Tempo)
	return nil
}

// applyTempo sets how often the blinds double. A new pace restarts the clock.
func applyTempo(m *game.Match, tempo string) {
	every := 15 * time.Minute
	switch tempo {
	case "fast":
		every = 5 * time.Minute
	case "slow":
		every = 0
	case "test":
		m.Timeouts[game.StatePlaying] = 3 * time.Second
		m.Timeouts[game.StatePreFlopBlind] = 2 * time.Second
		m.Timeouts[game.StateMidHandTrucoRaise] = 2 * time.Second
		m.Timeouts[game.StateEnvidoBetting] = 2 * time.Second
	}
	if every != m.BlindRaiseEvery {
		m.BlindRaiseEvery = every
		m.NextBlindRaise = time.Time{}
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
