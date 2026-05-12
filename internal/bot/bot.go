package bot

import (
	"encoding/json"
	"time"

	"trucker/internal/game"
	"trucker/internal/protocol"
)

// Bot is the actuator goroutine that wires a Brain to a Room's inbox/send channels.
// It knows nothing about the network layer — it reads/writes plain []byte.
const DefaultThinkMs = 1500

type Bot struct {
	PlayerID string

	name       string
	thinkMs    int
	brain      Brain
	sendToRoom func([]byte) // non-blocking write to Room.Inbox
	send       <-chan []byte
	done       <-chan struct{}

	seat         uint8   // 255 = not seated yet
	nextSeat     uint8   // next seat index to try on Sit
	seatPending  bool    // a Sit was sent; waiting for response
	lastSnapshot []byte  // cached for retry on ERROR
	requestState func()  // requests current state from the room
}

func NewBot(name string, thinkMs int, brain Brain, sendToRoom func([]byte),
	send <-chan []byte, done <-chan struct{}, initialSeat uint8, requestState func()) *Bot {
	return &Bot{
		name:         name,
		thinkMs:      thinkMs,
		brain:        brain,
		sendToRoom:   sendToRoom,
		send:         send,
		done:         done,
		seat:         255,
		nextSeat:     initialSeat,
		requestState: requestState,
	}
}

func (b *Bot) Run() {
	for {
		select {
		case <-b.done:
			return
		case msg, ok := <-b.send:
			if !ok {
				return
			}
			b.handleMsg(msg)
		}
	}
}

func (b *Bot) handleMsg(msg []byte) {
	var env struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(msg, &env); err != nil {
		return
	}

	switch env.Type {
	case "ERROR":
		if b.seat == 255 {
			// Sit was rejected (seat taken). Try the next seat after a short delay.
			b.seatPending = false
			b.nextSeat = (b.nextSeat + 1) % 9
			time.Sleep(200 * time.Millisecond)
			b.sendSit()
		} else if b.requestState != nil {
			// Request a fresh snapshot from the room. The room's sendErrorTo
			// also pushes one automatically (Phase 1), but the explicit
			// request covers cases where that push is dropped.
			b.requestState()
		}
	case "STATE_UPDATE":
		b.handleSnapshot(msg)
	}
}

func (b *Bot) handleSnapshot(msg []byte) {
	var envelope protocol.EnvelopeStateUpdate
	if err := json.Unmarshal(msg, &envelope); err != nil {
		return
	}
	snap := envelope.Payload

	b.lastSnapshot = msg

	// Track seating.
	if b.seat == 255 {
		if snap.YourSeat != 255 {
			b.seat = snap.YourSeat
			b.seatPending = false
		} else if !b.seatPending {
			b.sendSit()
			return
		} else {
			return // waiting for Sit response
		}
	}

	// Not our turn.
	if snap.ActorSeat != b.seat || len(snap.ValidActions) == 0 {
		return
	}

	view := buildView(snap, b.seat)

	if b.thinkMs > 0 {
		time.Sleep(time.Duration(b.thinkMs) * time.Millisecond)
	}

	action := b.brain.Decide(view)
	b.sendToRoom(encodeAction(action))
}

func (b *Bot) sendSit() {
	type sitPayload struct {
		Seat       uint8  `json:"seat"`
		PlayerName string `json:"player_name"`
	}
	type sitMsg struct {
		Action  string     `json:"action"`
		Payload sitPayload `json:"payload"`
	}
	data, _ := json.Marshal(sitMsg{
		Action: "sit",
		Payload: sitPayload{
			Seat:       b.nextSeat,
			PlayerName: b.name,
		},
	})
	b.seatPending = true
	b.sendToRoom(data)
}

// buildView constructs a BotView from a decoded snapshot. This is the structural
// enforcement that bots cannot cheat: the brain sees only what the snapshot exposes.
func buildView(snap protocol.Snapshot, seat uint8) BotView {
	view := BotView{
		YourSeat:  snap.YourSeat,
		ActorSeat: snap.ActorSeat,
		Stage:     parseStage(snap.Stage),
		StateID:   parseStateID(snap.State),
		Pots:      BotPots{Main: snap.Pots.Main, Envido: snap.Pots.Envido},
		BB:        snap.BB,
	}

	for _, ai := range snap.ValidActions {
		if kind, ok := parseActionKind(ai.Kind); ok {
			view.ValidActions = append(view.ValidActions, kind)
		}
	}

	for i, sv := range snap.Seats {
		if !sv.Occupied {
			continue
		}
		ss := SeatSummary{
			Seat:         uint8(sv.Index),
			Chips:        sv.Chips,
			Played:       sv.Played,
			Folded:       sv.Folded,
			BetThisRound: sv.BetThisRound,
		}
		if uint8(sv.Index) == seat {
			ss.CardCount = len(snap.Seats[i].Hand)
		} else {
			ss.CardCount = sv.HandCount
		}
		view.Seats = append(view.Seats, ss)
	}

	if int(seat) < len(snap.Seats) {
		view.YourHand = snap.Seats[seat].Hand
	}

	return view
}

func encodeAction(action game.Action) []byte {
	type msg struct {
		Action  string      `json:"action"`
		Payload interface{} `json:"payload,omitempty"`
	}

	m := msg{Action: actionKindStr(action.Kind)}

	switch action.Kind {
	case game.PlayCard:
		m.Payload = map[string]interface{}{"card": action.Card}
	case game.Raise:
		m.Payload = map[string]interface{}{"amount": action.Amount}
	case game.RaiseTruco:
		m.Payload = map[string]interface{}{"amount": action.Amount}
	case game.RaiseEnvido:
		m.Payload = map[string]interface{}{"amount": action.Amount}
	case game.Announce:
		m.Payload = map[string]interface{}{"score": action.Score}
	}

	data, _ := json.Marshal(m)
	return data
}

func actionKindStr(k game.ActionKind) string {
	switch k {
	case game.PlayCard:
		return "play_card"
	case game.Check:
		return "check"
	case game.Call:
		return "call"
	case game.Raise:
		return "raise"
	case game.Fold:
		return "fold"
	case game.RaiseTruco:
		return "raise_truco"
	case game.RaiseEnvido:
		return "raise_envido"
	case game.Announce:
		return "announce"
	case game.Sit:
		return "sit"
	default:
		return "unknown"
	}
}

func parseStage(s string) game.Stage {
	switch s {
	case "PreFlop":
		return game.PreFlop
	case "Hand1":
		return game.Hand1
	case "Hand2":
		return game.Hand2
	case "Hand3":
		return game.Hand3
	case "Settled":
		return game.Settled
	default:
		return game.PreFlop
	}
}

func parseStateID(s string) game.StateID {
	switch s {
	case "Playing":
		return game.StatePlaying
	case "TrucoBetting":
		return game.StateTrucoBetting
	case "EnvidoBetting":
		return game.StateEnvidoBetting
	case "End":
		return game.StateEnd
	default:
		return game.StatePlaying
	}
}

func parseActionKind(s string) (game.ActionKind, bool) {
	switch s {
	case "play_card":
		return game.PlayCard, true
	case "check":
		return game.Check, true
	case "call":
		return game.Call, true
	case "raise":
		return game.Raise, true
	case "fold":
		return game.Fold, true
	case "raise_truco":
		return game.RaiseTruco, true
	case "raise_envido":
		return game.RaiseEnvido, true
	case "announce":
		return game.Announce, true
	case "sit":
		return game.Sit, true
	default:
		return 0, false
	}
}

