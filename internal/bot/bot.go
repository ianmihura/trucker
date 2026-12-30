package bot

import (
	"encoding/json"
	"slices"
	"time"

	"trucker/internal/game"
	"trucker/internal/protocol"
)

// Bot is the actuator goroutine that wires a Brain to a Room's inbox/send channels.
// It knows nothing about the network layer — it reads/writes plain []byte.
const DefaultThinkMs = 1500

type Bot struct {
	PlayerID   string
	Aggression float64 // see BotView.Aggression

	name       string
	thinkMs    int
	brain      Brain
	sendToRoom func([]byte) // non-blocking write to Room.Inbox
	send       <-chan []byte
	done       <-chan struct{}

	seat        game.OptSeat // none = not seated yet
	nextSeat    game.Seat    // next seat index to try on Sit
	seatPending bool         // a Sit was sent; waiting for response
	sitTries    int          // rejected Sits; the bot gives up after trying every seat
	failed      bool         // the last action was rejected; play safe next time
}

func NewBot(name string, thinkMs int, brain Brain, sendToRoom func([]byte),
	send <-chan []byte, done <-chan struct{}, initialSeat game.Seat) *Bot {
	return &Bot{
		name:       name,
		thinkMs:    thinkMs,
		brain:      brain,
		sendToRoom: sendToRoom,
		send:       send,
		done:       done,
		nextSeat:   initialSeat,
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
		if !b.seat.OK {
			// Sit was rejected (seat taken). Try the next seat after a short delay.
			b.seatPending = false
			b.sitTries++
			if b.sitTries >= game.MaxPlayers {
				return // table is full
			}
			b.nextSeat = (b.nextSeat + 1) % game.MaxPlayers
			time.Sleep(200 * time.Millisecond)
			b.sendSit()
		} else {
			// The room follows every ERROR with a fresh snapshot. A deterministic
			// brain would repeat the rejected action, so play safe on that one.
			b.failed = true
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

	// Track seating.
	if !snap.YourSeat.OK {
		// A bot that lost its chips keeps b.seat, so it does not sit again until a new match.
		if b.seat.OK && snap.State == "Waiting" {
			time.Sleep(time.Duration(b.thinkMs) * time.Millisecond)
			b.nextSeat, b.seat, b.sitTries = b.seat.Seat, game.NoSeat, 0
		}
		if !b.seat.OK && !b.seatPending && snap.State != "End" {
			b.sendSit()
		}
		return
	}
	b.seat = snap.YourSeat
	b.seatPending = false

	// Not our turn.
	if snap.ActorSeat != b.seat || len(snap.ValidActions) == 0 {
		return
	}

	view := buildView(snap, b.seat.Seat)
	view.Aggression = b.Aggression

	if b.thinkMs > 0 {
		time.Sleep(time.Duration(b.thinkMs) * time.Millisecond)
	}

	// A message that arrived while thinking is newer than this snapshot.
	// Act on that instead, or the bot acts twice on one turn.
	select {
	case newer, ok := <-b.send:
		if ok {
			b.handleMsg(newer)
		}
		return
	default:
	}

	var action game.Action
	if b.failed {
		action = fallbackAction(view)
		b.failed = false
	} else {
		action = b.brain.Decide(view)
	}
	if action.Card != nil {
		// The brain saw piezas; the room wants the card as dealt.
		if i := slices.Index(view.YourHand, *action.Card); i >= 0 {
			action.Card = &snap.Seats[b.seat.Seat].Hand[i]
		}
	}
	clampAmount(&action, snap.ValidActions)
	b.sendToRoom(encodeAction(action))
}

// clampAmount fits a raise into the [min, max] range the room offers, so a
// brain's sizing never gets the action rejected.
func clampAmount(a *game.Action, infos []protocol.ActionInfo) {
	for _, ai := range infos {
		kind, ok := protocol.ParseActionKind(ai.Kind)
		if !ok || kind != a.Kind || ai.Payload == nil {
			continue
		}
		var r protocol.RaisePayload
		if json.Unmarshal(ai.Payload, &r) != nil {
			return
		}
		a.Amount = min(max(a.Amount, r.Min), r.Max)
		return
	}
}

func (b *Bot) sendSit() {
	type sitPayload struct {
		Seat       game.Seat `json:"seat"`
		PlayerName string    `json:"player_name"`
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
func buildView(snap protocol.Snapshot, seat game.Seat) BotView {
	view := BotView{
		YourSeat:    seat,
		ActorSeat:   snap.ActorSeat,
		Stage:       parseStage(snap.Stage),
		StateID:     parseStateID(snap.State),
		Pots:        BotPots{Main: snap.Pots.Main, Envido: snap.Pots.Envido},
		BB:          snap.BB,
		CurrentBet:  snap.CurrentBet,
		Muestra:     snap.Muestra,
		WithMuestra: snap.WithMuestra,
		NoFlor:      snap.NoFlor,
	}

	for _, ai := range snap.ValidActions {
		if kind, ok := protocol.ParseActionKind(ai.Kind); ok {
			view.ValidActions = append(view.ValidActions, kind)
		}
	}

	for i, sv := range snap.Seats {
		if !sv.Occupied {
			continue
		}
		ss := SeatSummary{
			Seat:         game.Seat(sv.Index),
			Chips:        sv.Chips,
			Played:       markPiezas(sv.Played, snap.Muestra),
			Folded:       sv.Folded,
			EnvidoFolded: sv.EnvidoFolded,
			BetThisRound: sv.BetThisRound,
		}
		if game.Seat(sv.Index) == seat {
			ss.CardCount = len(snap.Seats[i].Hand)
		} else {
			ss.CardCount = sv.HandCount
		}
		view.Seats = append(view.Seats, ss)
	}

	if int(seat) < len(snap.Seats) {
		view.YourHand = markPiezas(snap.Seats[seat].Hand, snap.Muestra)
	}

	return view
}

// markPiezas lets the brains rank cards without knowing about the muestra.
func markPiezas(cards []game.Card, muestra *game.Card) []game.Card {
	if muestra == nil {
		return cards
	}
	out := make([]game.Card, len(cards))
	for i, c := range cards {
		out[i] = game.UY(c, *muestra)
	}
	return out
}

func encodeAction(action game.Action) []byte {
	type msg struct {
		Action  string      `json:"action"`
		Payload interface{} `json:"payload,omitempty"`
	}

	m := msg{Action: protocol.ActionKindString(action.Kind)}

	switch action.Kind {
	case game.PlayCard:
		m.Payload = map[string]interface{}{"card": action.Card}
	case game.Raise:
		m.Payload = map[string]interface{}{"amount": action.Amount}
	case game.RaiseTruco:
		m.Payload = map[string]interface{}{"amount": action.Amount}
	case game.RaiseEnvido:
		m.Payload = map[string]interface{}{"amount": action.Amount}
	}

	data, _ := json.Marshal(m)
	return data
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
	case "TrucoBetting", "PreFlopBlind", "MidHandTrucoRaise":
		// Backend splits pre-flop blind from mid-hand truco raise, but both
		// project the wire string "TrucoBetting" so existing brain logic
		// (which switches on StateTrucoBetting and disambiguates via
		// view.Stage == PreFlop) keeps working unchanged. The split names
		// are accepted defensively in case projection ever exposes them.
		return game.StateTrucoBetting
	case "EnvidoBetting":
		return game.StateEnvidoBetting
	case "EnvidoReveal":
		return game.StateEnvidoReveal
	case "Waiting":
		return game.StateWaiting
	case "End":
		return game.StateEnd
	default:
		return game.StatePlaying
	}
}
