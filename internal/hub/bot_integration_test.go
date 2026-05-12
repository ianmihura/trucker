package hub

import (
	"encoding/json"
	"testing"
	"time"

	"trucker/internal/bot"
	"trucker/internal/protocol"
)

// hasEventKind returns true if any message in msgs contains a WireEvent of the given kind.
func hasEventKind(msgs []json.RawMessage, kind string) bool {
	for _, raw := range msgs {
		var env struct {
			Type    string            `json:"type"`
			Payload protocol.Snapshot `json:"payload"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}
		for _, ev := range env.Payload.Events {
			if ev.Kind == kind {
				return true
			}
		}
	}
	return false
}

// waitFor polls fn until it returns true or the timeout elapses.
func waitFor(t *testing.T, timeout time.Duration, fn func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// TestBotVsBot_FullHand spawns two SemiOptimal bots in an empty 2-seat room with a
// small stack so one player is eliminated quickly. Verifies GameOver and no panics/races.
func TestBotVsBot_FullHand(t *testing.T) {
	h := NewHub()
	// stack=50, BB=20 → ~2.5 BBs; game terminates in a few hands
	r := h.CreateRoom("test", 10, 20, 50, "test", 2)
	defer r.Stop()

	obs := newStubAgent("observer")
	obs.start(r)
	defer obs.stop()

	h.spawnBots(r.ID, 2, 0)

	ok := waitFor(t, 90*time.Second, func() bool {
		return hasEventKind(obs.received(), "GameOver")
	})
	if !ok {
		t.Fatalf("game did not reach GameOver within 90s; observer received %d messages",
			len(obs.received()))
	}
}

// TestHumanPlusBot_Responds places one human stub and one bot in a pre-started room.
// The bot should receive its snapshot and eventually act.
func TestHumanPlusBot_Responds(t *testing.T) {
	// Pre-seat two players and start the first hand before Run() begins.
	players := makePlayers(2)
	r := NewRoom(players, 10, 20, 1000, "standard")
	r.Match.StartHand() // hand is in progress before any agents connect
	go r.Run()
	defer r.Stop()

	human := newStubAgent("0")
	human.start(r)
	defer human.stop()

	botSend := make(chan []byte, 8)
	botAgent := &PlayerAgent{PlayerID: "1", Send: botSend}
	r.AddAgent(botAgent)

	sendFn := func(payload []byte) {
		select {
		case r.Inbox <- InboundMessage{Kind: MsgPlayerAction, PlayerID: "1", Payload: payload}:
		case <-r.Done:
		}
	}
	requestStateFn := func() {
		select {
		case r.Inbox <- InboundMessage{Kind: MsgRequestState, PlayerID: "1"}:
		case <-r.Done:
		}
	}
	b := bot.NewBot(
		"TestBot",
		0,
		bot.NewSemiOptimalBrain(),
		sendFn,
		botSend,
		r.Done,
		1,
		requestStateFn,
	)
	b.PlayerID = "1"
	go b.Run()

	// Human must receive at least one snapshot immediately on connect.
	ok := waitFor(t, 2*time.Second, func() bool {
		return len(human.received()) > 0
	})
	if !ok {
		t.Fatal("human received no messages")
	}

	// The bot should act on its turn, producing at least one more snapshot for the human.
	ok = waitFor(t, 5*time.Second, func() bool {
		return len(human.received()) >= 2
	})
	if !ok {
		t.Fatalf("bot never acted: human received only %d messages", len(human.received()))
	}
}

// TestBotMissesFrames verifies the room does not deadlock when a bot's send
// buffer is tiny and events arrive faster than the bot drains them.
func TestBotMissesFrames(t *testing.T) {
	h := NewHub()
	r := h.CreateRoom("test", 10, 20, 50, "test", 2)
	defer r.Stop()

	obs := newStubAgent("observer")
	obs.start(r)
	defer obs.stop()

	// Bot with a buffer of 1 — drops most frames.
	tinyBotSend := make(chan []byte, 1)
	tinyAgent := &PlayerAgent{PlayerID: "tiny-bot", Send: tinyBotSend}
	r.AddAgent(tinyAgent)

	sendFn := func(payload []byte) {
		select {
		case r.Inbox <- InboundMessage{Kind: MsgPlayerAction, PlayerID: "tiny-bot", Payload: payload}:
		case <-r.Done:
		}
	}
	requestStateFn := func() {
		select {
		case r.Inbox <- InboundMessage{Kind: MsgRequestState, PlayerID: "tiny-bot"}:
		case <-r.Done:
		}
	}
	b := bot.NewBot(
		"TinyBot",
		0,
		bot.NewSemiOptimalBrain(),
		sendFn,
		tinyBotSend,
		r.Done,
		0,
		requestStateFn,
	)
	b.PlayerID = "tiny-bot"
	go b.Run()

	// Second normal bot to keep the game moving. Small think delay prevents
	// flooding TinyBot's buffer while still exercising the drop-frame path.
	h.spawnBots(r.ID, 1, 10)

	// Room must not deadlock; game should eventually reach GameOver.
	// Generous timeout: if TinyBot misses a turn the auto-timer needs up to 30s.
	ok := waitFor(t, 90*time.Second, func() bool {
		return hasEventKind(obs.received(), "GameOver")
	})
	if !ok {
		t.Fatal("game deadlocked or did not complete within 90 seconds")
	}
}
