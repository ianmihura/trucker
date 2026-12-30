package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"trucker/internal/game"
	"trucker/internal/protocol"
	"trucker/internal/store"
)

const tickerInterval = time.Second

type MsgKind uint8

const (
	MsgPlayerAction MsgKind = iota
	MsgStartNextHand
)

type InboundMessage struct {
	Kind       MsgKind
	PlayerID   string
	PlayerName string // the account name; empty for bots, which name themselves
	Payload    []byte
}

type Room struct {
	ID            string
	Name          string // owned by the room goroutine after Run starts
	Tempo         string // owned by the room goroutine after Run starts
	Match         *game.Match
	agents        map[string]Agent // only the room goroutine reads/writes this
	Inbox         chan InboundMessage
	Done          chan struct{}
	register      chan Agent // AddAgent sends here; room goroutine owns agent lifecycle
	unregister    chan Agent
	configure     chan configureReq
	botAggression float64        // set before Run; see bot.Bot.Aggression
	log           *store.RoomLog // nil when the room is not saved
	closed        bool           // set before Done closes: the room must not come back after a restart
	summary       atomic.Value   // stores RoomSummary; written by room goroutine, read by ListRooms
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

func NewRoom(cfg RoomConfig, players []*game.PlayerState, withMuestra, noFlor bool) *Room {
	m := game.NewMatch(players, cfg.SB, cfg.BB, cfg.Stack, withMuestra, nil)
	m.Configure(cfg.settings(len(players), withMuestra, noFlor))
	return newRoom(store.Room{
		ID:            fmt.Sprintf("room-%d", time.Now().UnixNano()),
		Name:          cfg.Name,
		Tempo:         cfg.Tempo,
		BotAggression: cfg.BotAggression,
	}, m)
}

func newRoom(info store.Room, m *game.Match) *Room {
	r := &Room{
		ID:            info.ID,
		Name:          info.Name,
		Tempo:         info.Tempo,
		Match:         m,
		agents:        make(map[string]Agent),
		Inbox:         make(chan InboundMessage, 64),
		Done:          make(chan struct{}),
		register:      make(chan Agent),
		unregister:    make(chan Agent),
		configure:     make(chan configureReq),
		botAggression: info.BotAggression,
	}
	setTimeouts(m, info.Tempo)
	r.updateSummary()
	return r
}

func (r *Room) Run() {
	ticker := time.NewTicker(tickerInterval)
	defer ticker.Stop()

	// We wait for players to sit before starting the hand.
	// r.Match.StartHand() will be called when enough players are seated.
	r.updateSummary()
	if r.Match.Stage == game.Settled && r.Match.StateID != game.StateEnd {
		r.scheduleNextHand() // the last server stopped between two hands
	}

	for {
		r.log.Append(r.Match.TakeUnsaved())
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
			r.log.End(r.closed)
			for _, a := range r.agents {
				a.Close() // the client reconnects, maybe to another server
			}
			return
		}
	}
}

func (r *Room) scheduleNextHand() {
	time.AfterFunc(4*time.Second, func() {
		select {
		case r.Inbox <- InboundMessage{Kind: MsgStartNextHand}:
		case <-r.Done:
		}
	})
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
	if msg.PlayerName != "" {
		action.PlayerName = msg.PlayerName
	}
	seat := r.Match.SeatOf(msg.PlayerID)
	if action.Kind != game.Sit {
		action.Seat = seat.Seat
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
	case game.Sit:
		evs, err = r.Match.Apply(action)
	default:
		if seat.OK {
			evs, err = r.Match.Apply(action)
		} else {
			err = errors.New("no estás sentado")
		}
	}
	if err != nil {
		r.sendErrorTo(msg.PlayerID, err)
		return
	}
	r.broadcast(evs)
	r.updateSummary()
}

func (r *Room) broadcast(events []game.Event) {
	for _, ev := range events {
		if ev.Kind == game.EvHandWon && r.Match.StateID != game.StateEnd {
			r.scheduleNextHand()
		}
	}

	for _, agent := range r.agents {
		seat := r.Match.SeatOf(agent.PlayerID())
		view, err := protocol.Project(r.Match, seat, events)
		if err != nil {
			panic(fmt.Errorf("projection failed for %s: %w", agent.PlayerID(), err))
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
		panic(fmt.Errorf("snapshot projection failed for %s: %w", agent.PlayerID(), err))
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

// applyConfig must be called from the room goroutine.
func (r *Room) applyConfig(cfg RoomConfig) error {
	if err := r.Match.Configure(cfg.settings(cfg.Capacity, r.Match.WithMuestra(), r.Match.NoFlor)); err != nil {
		return err
	}
	r.Name = cfg.Name
	r.Tempo = cfg.Tempo
	setTimeouts(r.Match, cfg.Tempo)
	r.log.Rename(r.Name, r.Tempo)
	return nil
}

func (c RoomConfig) settings(seats int, withMuestra, noFlor bool) game.Settings {
	// The tempo sets how often the blinds double.
	every := 15 * time.Minute
	switch c.Tempo {
	case "fast":
		every = 5 * time.Minute
	case "slow":
		every = 0
	}
	return game.Settings{
		Seats: seats, SB: c.SB, BB: c.BB, Stack: c.Stack,
		BlindRaiseEvery: every, WithMuestra: withMuestra, NoFlor: noFlor,
	}
}

// setTimeouts makes turns short in tests.
func setTimeouts(m *game.Match, tempo string) {
	if tempo == "test" {
		m.Timeouts[game.StatePlaying] = 3 * time.Second
		m.Timeouts[game.StatePreFlopBlind] = 2 * time.Second
		m.Timeouts[game.StateMidHandTrucoRaise] = 2 * time.Second
		m.Timeouts[game.StateEnvidoBetting] = 2 * time.Second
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
