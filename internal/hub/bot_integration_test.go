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

// TestBotVsBot_FullHand spawns two Tight bots in an empty 2-seat room with a
// small stack so one player is eliminated quickly. Verifies GameOver and no panics/races.
func TestBotVsBot_FullHand(t *testing.T) {
	t.Parallel()
	t.Run("without muestra", func(t *testing.T) { t.Parallel(); playBotMatch(t, false) })
	t.Run("with muestra", func(t *testing.T) { t.Parallel(); playBotMatch(t, true) })
}

func playBotMatch(t *testing.T, withMuestra bool) {
	h := NewHub(nil)
	// stack=30, BB=20: the blinds put players all-in, so the game ends in a few hands
	r := h.CreateRoom(RoomConfig{Name: "test", SB: 10, BB: 20, Stack: 30, Tempo: "test", Capacity: 2}, withMuestra, false)
	defer r.Stop()

	obs := newStubAgent("observer")
	obs.start(r)
	defer obs.stop()

	h.spawnBots(r.ID, 2, 0, "random")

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
	t.Parallel()
	// Pre-seat two players and start the first hand before Run() begins.
	players := makePlayers(2)
	r := NewRoom(RoomConfig{Name: "test", SB: 10, BB: 20, Stack: 1000, Tempo: "standard"}, players, false, false)
	r.Match.StartHand() // hand is in progress before any agents connect
	go r.Run()
	defer r.Stop()

	human := newStubAgent("0")
	human.start(r)
	defer human.stop()

	botAgent := newBotAgent("1", "TestBot", 0, bot.NewTightBrain(), r, 1, 8)
	r.AddAgent(botAgent)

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
	t.Parallel()
	h := NewHub(nil)
	r := h.CreateRoom(RoomConfig{Name: "test", SB: 10, BB: 20, Stack: 30, Tempo: "test", Capacity: 2}, false, false)
	defer r.Stop()

	obs := newStubAgent("observer")
	obs.start(r)
	defer obs.stop()

	// Bot with a buffer of 1 — drops most frames.
	tinyBot := newBotAgent("tiny-bot", "TinyBot", 0, bot.NewTightBrain(), r, 0, 1)
	r.AddAgent(tinyBot)

	// Second normal bot to keep the game moving. Small think delay prevents
	// flooding TinyBot's buffer while still exercising the drop-frame path.
	h.spawnBots(r.ID, 1, 10, "random")

	// Room must not deadlock; game should eventually reach GameOver.
	// Generous timeout: if TinyBot misses a turn the auto-timer needs up to 30s.
	ok := waitFor(t, 90*time.Second, func() bool {
		return hasEventKind(obs.received(), "GameOver")
	})
	if !ok {
		t.Fatal("game deadlocked or did not complete within 90 seconds")
	}
}
