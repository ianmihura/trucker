package hub

import (
	mrand "math/rand/v2"

	"trucker/internal/bot"
)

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

// BotAgent wires a bot.Bot to the room via the Agent interface.
// The bot runs in its own goroutine; Send delivers snapshots to it non-blocking.
type BotAgent struct {
	id       string
	outbound chan []byte
}

func newBotAgent(id, name string, thinkMs int, brain bot.Brain, room *Room, initialSeat uint8, bufSize int) *BotAgent {
	outbound := make(chan []byte, bufSize)
	ba := &BotAgent{id: id, outbound: outbound}

	sendFn := func(payload []byte) {
		select {
		case room.Inbox <- InboundMessage{Kind: MsgPlayerAction, PlayerID: id, Payload: payload}:
		case <-room.Done:
		}
	}
	reqStateFn := func() {
		select {
		case room.Inbox <- InboundMessage{Kind: MsgRequestState, PlayerID: id}:
		case <-room.Done:
		}
	}

	b := bot.NewBot(name, thinkMs, brain, sendFn, outbound, room.Done, initialSeat, reqStateFn)
	b.PlayerID = id
	go b.Run()
	return ba
}

func (b *BotAgent) PlayerID() string { return b.id }

func (b *BotAgent) Send(payload []byte) {
	select {
	case b.outbound <- payload:
	default:
	}
}

func (b *BotAgent) Close() {}
