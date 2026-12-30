package hub

import (
	mrand "math/rand/v2"

	"trucker/internal/bot"
	"trucker/internal/game"
)

// brains lists the brains an admin can pick by name.
var brains = []struct {
	name  string
	brain bot.Brain
}{
	{"astuto", bot.SharpBrain{}},
	{"conservador", bot.TightBrain{}},
	{"mentiroso", bot.BlufferBrain{}},
	{"agresivo", bot.AggressiveBrain{}},
}

func BrainNames() []string {
	names := make([]string, len(brains))
	for i, b := range brains {
		names[i] = b.name
	}
	return names
}

// brainByName returns the named brain, or a random one for "random" or an unknown name.
func brainByName(name string) bot.Brain {
	for _, b := range brains {
		if b.name == name {
			return b.brain
		}
	}
	return randomBrain()
}

func randomBrain() bot.Brain {
	switch mrand.IntN(4) {
	case 0:
		return bot.SharpBrain{}
	case 1:
		return bot.TightBrain{}
	case 2:
		return bot.TightBrain{}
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

func newBotAgent(id, name string, thinkMs int, brain bot.Brain, room *Room, initialSeat game.Seat, bufSize int) *BotAgent {
	outbound := make(chan []byte, bufSize)
	ba := &BotAgent{id: id, outbound: outbound}

	sendFn := func(payload []byte) {
		select {
		case room.Inbox <- InboundMessage{Kind: MsgPlayerAction, PlayerID: id, Payload: payload}:
		case <-room.Done:
		}
	}
	b := bot.NewBot(name, thinkMs, brain, sendFn, outbound, room.Done, initialSeat)
	b.PlayerID = id
	b.Aggression = room.botAggression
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
