# Phase 8 — Bot Players

Optional computer-controlled players that fill empty seats. Bots are configured per-room via a JSON file, plug into the same `Room.Inbox` / `Send` channel pipeline as human `PlayerAgent`s, and know nothing about the network layer. The game engine cannot distinguish a bot from a human.

## Dependencies

- **Phase 2** — FSM and `rules/` packages (envido score, card hierarchy) are used by the brain.
- **Phase 3** — `Room.Inbox` is the integration point; bots push `InboundMessage`s the same way agents do.
- **Phase 4** — Bots decode their per-seat JSON snapshot (same bytes a browser client would receive). The brain cannot structurally access opponents' hands — the projection guarantees it.
- **Phase 5** — Bots issue a `Sit` action to join a room, exactly like a human pressing the "Sit Down" button.

## Required context

- [`./task.md`](./task.md) §2 (design principles — "Transport is separate from game"; bots extend this: the brain knows no transport)
- [`./task.md`](./task.md) §4 (wire types — the bot decodes the same `STATE_UPDATE` a browser receives)
- [`./task.md`](./task.md) §6 (concurrency model — bots feed `Room.Inbox`; the room goroutine is still the only writer of `Match`)
- [`./rules.md`](./rules.md) — game rules

## Goal

A room can be configured with zero or more bots at creation time. Each bot behaves as a seated player: it receives per-seat snapshots, uses a pluggable `Brain` to decide its next action, and sends that action through the room's normal inbox. A "semi-optimal" brain ships in this phase; its difficulty is tunable. Adding smarter brains later requires only a new `Brain` implementation.

---

## File structure

```
internal/bot/
├── brain.go            # Brain interface + BotView
├── brain_random.go     # RandomBrain  (baseline / testing aid)
├── brain_semi.go       # SemiOptimalBrain (ships in this phase)
├── bot.go              # Bot actuator: goroutine that wires Brain ↔ Room
└── config.go           # BotConfig, BotDifficulty, JSON loading

bot_config.json         # default config file (root of repo, gitignored-safe)
```

**Import direction:** `internal/bot` may import `internal/game` (for rules and types) and `internal/protocol` (to decode snapshots). It must never import `internal/hub` or `internal/server` — the hub passes a write-only inbox channel and a read-only send channel to the bot; no Room pointer is exposed.

---

## Tasks

### 1. Bot configuration (`internal/bot/config.go`)

```go
type BotDifficulty string

const (
    DifficultyRandom      BotDifficulty = "random"
    DifficultySemiOptimal BotDifficulty = "semi_optimal"
)

type BotEntry struct {
    Name       string        `json:"name"`
    Difficulty BotDifficulty `json:"difficulty"`
    ThinkMs    int           `json:"think_ms"` // artificial delay, 0 = instant
}

type BotConfig struct {
    Bots []BotEntry `json:"bots"`
}
```

- `LoadBotConfig(path string) (*BotConfig, error)` — reads and validates the JSON file. Missing file → empty config (no bots), not an error.
- Zero bots is the default: the game works exactly as before if no config is provided or the config has no entries.
- `ThinkMs` adds a sleep before sending the action so bots don't feel instant. Suggested default: 600ms.

Example `bot_config.json`:

```json
{
  "bots": [
    { "name": "Paco",  "difficulty": "semi_optimal", "think_ms": 600 },
    { "name": "Lulú",  "difficulty": "random",       "think_ms": 300 }
  ]
}
```

---

### 2. Brain interface (`internal/bot/brain.go`)

```go
// BotView is the bot's permitted view of the game — exactly what the per-seat
// JSON snapshot exposes. The brain cannot see opponents' hands or the deck.
type BotView struct {
    YourSeat     uint8
    YourHand     []game.Card      // cloned from snapshot.Seats[YourSeat].Hand
    ValidActions []game.ActionKind
    Seats        []SeatSummary    // public info for each seat
    Pots         BotPots
    Stage        game.Stage
    ActorSeat    uint8
}

type SeatSummary struct {
    Seat         uint8
    Chips        int
    CardCount    int          // opponents only; own count derived from YourHand
    Played       []game.Card  // face-up
    Folded       bool
    BetThisRound int
}

type BotPots struct {
    Main   int
    Envido int
}

// Brain decides the next action given the bot's permitted view of the game.
// Decide must return an action whose Kind is in view.ValidActions.
// If it returns an invalid kind the room will send back an ERROR and the bot
// retries on the next snapshot — no crash.
type Brain interface {
    Decide(view BotView) game.Action
}
```

`BotView` is populated by the bot actuator from the decoded snapshot — not directly from `game.Match`. This is the structural enforcement that bots cannot cheat: the actuator decodes the same bytes the browser would receive.

---

### 3. RandomBrain (`internal/bot/brain_random.go`)

Picks a uniformly random valid action. For `PlayCard`, picks a random card from the hand. For `Raise`/`RaiseEnvido`, bets a random multiple of the big blind above the current bet.

Purpose: smoke-test harness and baseline for testing the actuator; not intended for real games.

---

### 4. SemiOptimalBrain (`internal/bot/brain_semi.go`)

One file, one exported type. The brain evaluates the hand once per call to `Decide` and applies a tiered decision table. No lookahead, no opponent modelling.

#### 4a. Hand evaluation helpers (unexported)

```go
// cardStrength returns a [0,1] score for a single card using the truco hierarchy.
// Mirrors rules.Rank but normalised; 1.0 = ancho de espada, 0.0 = worst card.
func cardStrength(c game.Card) float64

// handStrength returns the mean strength of the bot's current hand.
func handStrength(hand []game.Card) float64

// bestCard returns the highest-ranked card in hand (for "play best first").
func bestCard(hand []game.Card) game.Card

// worstCard returns the lowest-ranked card in hand (to bluff or preserve strong cards).
func worstCard(hand []game.Card) game.Card
```

Reuse `internal/game/rules` for the canonical hierarchy values; don't reimplement ranking here.

#### 4b. Decision table

| State | Situation | Action |
|---|---|---|
| `TrucoBetting` (PreFlop) | `handStrength > 0.65` | Raise to 2× BB |
| `TrucoBetting` (PreFlop) | `handStrength > 0.35` | Call |
| `TrucoBetting` (PreFlop) | weak | Fold |
| `TrucoBetting` (mid-hand) | `handStrength > 0.5` | Call or raise if raised-at |
| `TrucoBetting` (mid-hand) | weak and facing raise | Fold |
| `EnvidoBetting` | `envidoScore ≥ 27` | Raise to pot + 10 |
| `EnvidoBetting` | `envidoScore ≥ 20` | Call |
| `EnvidoBetting` | `envidoScore < 20` | Fold |
| `Announcing` | — | Announce true score |
| `Playing` | leading (no card played this trick) | Play `bestCard` |
| `Playing` | responding, can beat the played card | Play the weakest winning card |
| `Playing` | responding, cannot beat | Play `worstCard` (save best for next trick) |
| `RaiseTruco` available | `handStrength > 0.7` | RaiseTruco |

`envidoScore` is computed with `rules.EnvidoScore(hand, nil)` — same function the FSM uses. The brain sees the exact same value the rules engine will evaluate.

#### 4c. Raise amounts

- Truco Raise: always go to 2× BB as a simple heuristic. Avoids all-in bluffs in early game.
- EnvidoBetting Raise: current pot size + 10 chips, capped at own chip stack.

These are conservative defaults; they can be made configurable via a `SemiOptimalConfig` struct passed to the constructor if tuning is desired later.

---

### 5. Bot actuator (`internal/bot/bot.go`)

```go
type Bot struct {
    PlayerID string
    entry    BotEntry
    brain    Brain
    inbox    chan<- hub.InboundMessage // write-only handle to Room.Inbox
    send     <-chan []byte             // read from Room, same as agent.Send
    done     <-chan struct{}           // Room.Done; bot exits when room stops
}

func NewBot(entry BotEntry, brain Brain, inbox chan<- hub.InboundMessage,
            send <-chan []byte, done <-chan struct{}) *Bot
```

`Bot.Run()` is the actuator goroutine:

```
loop:
  msg := <-bot.send          // wait for a snapshot from the room
  view := decodeSnapshot(msg) // unmarshal; populate BotView
  if view.ActorSeat != bot.seat:
      continue               // not our turn; discard
  if not view.myTurn():
      continue
  sleep(entry.ThinkMs)       // artificial think delay
  action := bot.brain.Decide(view)
  payload := encodeAction(action)  // same wire format as a human client
  bot.inbox <- InboundMessage{PlayerID: bot.PlayerID, Payload: payload}
```

Key properties:
- **No game knowledge in the actuator.** It only marshals/unmarshals JSON and forwards bytes. The brain is the only place with game logic.
- **The bot never blocks the room loop.** It reads from its `send` channel asynchronously; the room's `default:` drop on full channels applies equally to bots.
- **Missed frames are safe.** If the bot's `send` buffer fills (it's thinking too slowly), the room drops the frame. The bot will see the next snapshot and act on the current state — it never acts on stale state.

#### 5a. Encoding bot actions

`encodeAction(action game.Action) []byte` produces the same wire JSON a human browser would send:

```json
{"action":"call"}
{"action":"raise","payload":{"amount":40}}
{"action":"play_card","payload":{"card":{"rank":1,"suit":"espada"}}}
```

This is the exact format `protocol.ParseAction` expects — no special path for bots.

---

### 6. Hub / room integration (`internal/hub/hub.go`, `internal/hub/room.go`)

`Hub.SpawnBots(roomID string, cfg *bot.BotConfig, sessions *server.SessionStore)`:

1. For each `BotEntry` in `cfg.Bots`:
   a. Generate a `PlayerID` (`"bot-{uuid}"`).
   b. Register a session in `SessionStore` so `JoinRoom` can validate the token.
   c. Create a `Brain` matching `entry.Difficulty`.
   d. Allocate a `send chan []byte` (buffer 8 — bots don't need a deep queue).
   e. Register a bare `PlayerAgent{PlayerID, Send: send}` in the room via `AddAgent`.
   f. Issue a `Sit` action via `Room.Inbox` to claim a seat.
   g. Start `bot.Run()` as a goroutine, passing the room's `Inbox` as write-only, `send` as read-only, and `Room.Done`.

`Hub.CreateRoom` gains an optional bots parameter or `SpawnBots` is called separately after creation — the latter is cleaner (room lifecycle and bot lifecycle are decoupled).

The room loop requires **no changes**: bots are indistinguishable from human agents.

---

## Tests

### Unit tests (`internal/bot/brain_semi_test.go`)

- **Strong hand → raise.** Construct a `BotView` with high-strength cards and TrucoBetting state. Assert `Decide` returns `game.Raise` or `game.RaiseTruco`.
- **Weak hand facing raise → fold.** Mid-hand TrucoBetting with a high `CurrentBet`. Assert `Decide` returns `game.Fold`.
- **High envido → raise, low envido → fold.** Two views at `EnvidoBetting`, one with score 30, one with score 15.
- **Playing — leading → best card.** Assert the returned card is the highest-rank card in hand.
- **Playing — losing trick → worst card.** Provide a view where the current trick's leading card cannot be beaten; assert the bot preserves its strong card.
- **Always returns a valid action kind.** For 50 random `BotView`s generated with varying `ValidActions`, assert `Decide` always returns a kind in `ValidActions`.

### Integration test (`internal/hub/bot_integration_test.go`)

- **Bot-vs-bot full hand.** Create a room, spawn 2 bots (`SemiOptimalBrain`), let them play until `EvGameOver`. Assert: the game terminates within 500 `Apply` calls (no infinite loop), the winning player has all chips, no panics.
- **Human + bot.** Create a room with 1 human stub agent and 1 bot. Drive the human's actions manually via `Room.Inbox`. Assert the bot responds on its turn and the human agent receives broadcasts.
- **Bot misses frames gracefully.** Give the bot a `send` channel of size 1. Flood the inbox with events. Assert: the room does not deadlock, the game continues, the bot eventually acts correctly when it drains its channel.
- **Config loading.** `LoadBotConfig` with a valid JSON returns the expected entries. Missing file returns empty config without error. Invalid JSON returns error.

---

## Acceptance criteria

- A room configured with 2 bots plays a complete match (through `EvGameOver`) without panics, deadlocks, or data races (verified with `-race`).
- A human player in the same room as bots receives correct per-seat snapshots (no opponent hand leakage, correct `valid_actions`).
- Adding a third `BotDifficulty` value requires only: a new `brain_X.go` file and one `case` in `newBrain`. Zero changes to the actuator, hub, room, or protocol.
- `LoadBotConfig` with a missing or empty file defaults to zero bots — the server starts normally even if the config file does not exist.

---

## Gotchas

- **Bot ≠ omniscient.** The actuator feeds the brain a `BotView` built from the JSON snapshot, not from `*game.Match`. Do not pass `*game.Match` to the brain — that would let any brain implementer read opponents' hands, defeating Phase 4's redaction.
- **Circular import risk.** `internal/bot` must not import `internal/hub`. Pass `Room.Inbox` as a plain `chan<- InboundMessage` and `Room.Done` as a plain `<-chan struct{}` — only the channel values, not the Room.
- **Sit race.** When `SpawnBots` issues `Sit` actions, seats are claimed on a first-come basis. If two bots try to sit simultaneously, one will get an error back. `Bot.Run()` must handle `ERROR` responses from the room by retrying the `Sit` after a short delay.
- **ThinkMs and timers.** In Phase 7, turn timers auto-fold players who don't act in time. Bot `ThinkMs` must be well under the turn-timer threshold (suggested: keep `ThinkMs ≤ 2000` and never lower than the auto-fold threshold).
- **No lookahead, by design.** The semi-optimal brain evaluates only the current hand — no opponent-modelling, no game-tree search. This is intentional: it keeps the brain testable, fast, and easy to reason about. A MCTS or RL brain is a future `Brain` implementation, not a change to this phase.
- **Bot names in the UI.** The `Name` field in `BotEntry` flows through `PlayerState.Name` and appears in the `SeatView` like any other player's name. Consider a suffix convention (e.g., `"Paco 🤖"`) so humans can distinguish bots at the table, though the server does not enforce this.

---

## Open questions touched

- **How many bots per room?** Uncapped in the engine; constrained by available seats (`len(Match.Players) - 1` at most, so at least one seat for a human). The config file is the practical cap.
- **Bot persistence across reconnects.** Bots do not disconnect (no real WS). If the server restarts, bots must be re-spawned (the room is lost). Deferred to Phase 7's graceful-shutdown work.
- **Difficulty progression / ratings.** Out of scope for Phase 8. The `BotDifficulty` string is open-ended so a future phase can add `"mcts"` or `"rl"` without changing the config schema.
