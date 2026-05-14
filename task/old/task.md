# Implementation Plan: Trucker

Trucker is a 4-player card game combining the card mechanics of Argentine Truco with the betting mechanics of poker. Players bet chips with check/call/raise/fold instead of playing for fixed points. Game logic is encoded in a finite state machine. Rules are defined in [trucker-reglas.md](trucker-reglas.md). The FSM model is defined in [fsm.md](fsm.md).

This document is the implementation plan: file structure, types, FSM, communication, and build order.

---

## 1. Technology Stack

- **Backend:** Go (stdlib + `gorilla/websocket`)
- **Frontend (Lobby):** HTMX + Tailwind CSS, server-rendered
- **Frontend (Table):** Alpine.js + WebSockets, reactive state-driven UI
- **Deployment:** Docker

---

## 2. Design Principles

1. **Server is authoritative.** The client proposes actions (`play_card`, `raise 50`); the server validates and decides outcomes. The client never declares "I won."
2. **The FSM is the only mutator of game state.** Game state changes only via `match.Apply(action) → []Event`. Nothing else writes to `Match`.
3. **Game state is pure data.** Types in `internal/game/` have no I/O, no goroutines, no `*websocket.Conn`. They serialize cleanly and are unit-testable in isolation.
4. **Transport is separate from game.** A `PlayerAgent` (in `internal/hub/`) owns the WebSocket. It pumps bytes; it knows no rules.
5. **Projection per player, not broadcast.** The server never ships full table state. Each player gets a view with their hand visible and others' hidden.
6. **Stateless UI.** On reconnect, the client sends a session token and gets a complete `STATE_UPDATE`. The UI rebuilds entirely from that single message.
7. **One goroutine per Room.** Each room is a single goroutine reading actions from a channel. No locks on game state — serialization is structural.

---

## 3. File Structure

```
trucker/
├── cmd/
│   └── server/
│       └── main.go              # Entry point: wires Hub, HTTP, WS routes
│
├── internal/
│   ├── game/                    # Pure logic — no I/O, no net, no goroutines
│   │   ├── card.go              # Card, Suit, Rank
│   │   ├── deck.go              # 40-card Spanish deck, shuffle, deal
│   │   ├── match.go             # Match struct, Apply(action) entry point
│   │   ├── player.go            # PlayerState struct (in-game player data)
│   │   ├── action.go            # Action struct (kind + actor seat + payload); ActionKind enum
│   │   ├── event.go             # Event types: CardPlayed, BetPlaced, TrickWon, PotAwarded, PhaseChanged
│   │   ├── stage.go             # Stage enum: PreFlop, Hand1, Hand2, Hand3, Settled
│   │   ├── fsm/                 # FSM states (one file per state)
│   │   │   ├── state.go         # State interface, common helpers
│   │   │   ├── playing.go       # PlayingState: play card, raise truco, raise envido (pre-flop only)
│   │   │   ├── truco_bet.go     # TrucoBettingState: check/call/raise/fold on main pot
│   │   │   ├── envido_bet.go    # EnvidoBettingState: check/call/raise/fold on envido side pot
│   │   │   ├── announcing.go    # AnnouncingState: each player announces envido score
│   │   │   └── end.go           # EndState: hand finished, terminal
│   │   └── rules/
│   │       ├── hierarchy.go     # Card ranking for trick resolution (truco bravo, falso, etc.)
│   │       ├── envido.go        # Envido score from a hand (with optional muestra)
│   │       ├── flor.go          # Flor detection + scoring (always beats any envido)
│   │       └── trick.go         # Trick winner; hand winner (incl. triple parda split)
│   │
│   ├── hub/                     # Concurrency and transport
│   │   ├── hub.go               # Hub: room registry, lifecycle, lobby ops
│   │   ├── room.go              # Room: goroutine owning one Match; main select loop
│   │   └── agent.go             # PlayerAgent: read/write pumps for one WS connection
│   │
│   ├── protocol/
│   │   ├── inbound.go           # Decode wire JSON → game.Action (server attaches actor seat)
│   │   ├── outbound.go          # Wire types: Snapshot, SelfView, OpponentView; JSON encoding
│   │   └── projection.go        # Build per-seat Snapshot from Match (redacts hands, deck, history)
│   │
│   └── server/
│       ├── http.go              # Lobby HTTP handlers (create/list/join room)
│       ├── ws.go                # WebSocket upgrade endpoint
│       └── session.go           # Session tokens, reconnect identity
│
├── web/
│   ├── templates/               # HTMX server-side templates (lobby)
│   │   ├── layout.html          # Base layout with Tailwind
│   │   ├── lobby.html           # Room list partial
│   │   ├── room.html            # Seat layout & "Sit" buttons
│   │   └── name_form.html       # Initial name capture form
│   └── static/                  # Alpine.js bundle, Tailwind output, sprites
│
├── example/                     # Reference FSM from classic Argentine truco
├── fsm.md                       # FSM specification
├── trucker-reglas.md            # Rules (differences with truco)
└── task.md                      # This document
```

**Import direction (enforced by package layout):**

```
game ← protocol ← hub ← server
```

Arrows point in the *only* allowed import direction. `internal/game` has zero imports from other internal packages; `internal/protocol` may import `game` but never `hub` or `server`; etc. Violating this means the layering is wrong.

---

## 4. Core Types

### Game State (pure data)

```go
// internal/game/player.go
type PlayerState struct {
    ID       string
    Name     string
    Seat     uint8        // index into Match.Players
    Chips    int          // remaining stack
    Hand     []Card       // hidden from other players when projected
    Played   []Card       // face-up cards already played; kept after fold (greyed by client)
    Folded   bool
    BetThisRound      int // chips committed in the current betting round
    CommittedThisHand int // total chips committed since hand started (for side pots)
}
```

```go
// internal/game/match.go
type Match struct {
    ID         string
    Players    []*PlayerState     // length 2..9; nil entries = empty seat
    Dealer     uint8              // rotates anticlockwise each hand
    SB, BB     int                // blind sizes (in chips)

    Deck       []Card
    Muestra    *Card              // nil if not playing with muestra
    MainPot    int
    EnvidoPot  int

    Stage      Stage              // PreFlop, Hand1, Hand2, Hand3, Settled
    StateID    StateID            // current FSM state
    ActorSeat  uint8              // whose turn

    // Per-stage scratch
    CurrentBet     int             // highest bet in current round (truco or envido)
    LastRaiserSeat uint8           // who must be reached for a betting round to close
    AskEnvidoOpen  bool            // is envido side pot still acceptable for new bets

    Tricks         [3]TrickResult  // winner per trick (or parda)
    EnvidoScores   []EnvidoScore   // length == len(Players); see encoding below

    History []Action               // append-only log; replay & audit; never projected
}

// EnvidoScore is encoded as uint8:
//   0..33     declared envido score
//   100..133  "son buenas": player ceded; value is winner_score + 100
//   199       flor declared without point detail
//   200..254  flor with known points: flor_points + 200
//   255       undeclared
type EnvidoScore uint8

const EnvidoUndeclared EnvidoScore = 255
```

```go
// internal/game/action.go
// Every action carries the seat performing it. The seat is set by the room
// from the authenticated PlayerID *before* calling Match.Apply — clients
// cannot forge it on the wire.
type Action struct {
    Kind   ActionKind   // PlayCard, Check, Call, Raise, Fold, AskEnvido, Announce, Sit
    Seat   int          // who is acting; not deserialized from the client
    Card   *Card        // for PlayCard
    Amount int          // for Raise, AskEnvido
    Score  int          // for Announce
}
```

```go
// internal/game/match.go — supporting types and methods

type TrickResult struct {
    Winner uint8      // seat index; 255 = parda (tie); 254 = unresolved
    Cards  []Card     // card played per seat (zero value if seat folded before this trick)
}

// Apply delegates to the current FSM state. Single mutator of Match.
func (m *Match) Apply(a Action) ([]Event, error)

// SeatOf returns the seat index for a player, or 255 if not seated.
func (m *Match) SeatOf(playerID string) uint8

// CheckTimers is called periodically by the room loop. Inspects per-seat
// turn deadlines and emits TurnTimedOut / AutoFolded events as needed.
// Returns nil when nothing changed.
func (m *Match) CheckTimers() []Event

// StartHand reshuffles, deals, posts blinds, rotates the dealer, and
// re-enters TrucoBetting in PreFlop. Called from settle() at the end of
// each hand and once at match start.
func (m *Match) StartHand()
```

### Transport (knows about net)

```go
// internal/hub/agent.go
type PlayerAgent struct {
    PlayerID string
    RoomID   string         // set during WS upgrade in server/ws.go after session→room lookup
    Conn     *websocket.Conn
    Send     chan []byte    // buffered; drained by writePump
    // No game state. No rule knowledge.
}
```

```go
// internal/hub/room.go — supporting types
type InboundMessage struct {
    PlayerID string  // authenticated; trusted by the room
    Payload  []byte  // raw client JSON; parsed by protocol.ParseAction
}
```

```go
// internal/hub/room.go
type Room struct {
    ID      string
    Match   *game.Match
    Agents  map[string]*PlayerAgent  // keyed by PlayerID
    Inbox   chan InboundMessage      // agents push; loop pops
    Done    chan struct{}
}
```

The `Room` is the only place game state and transport state coexist. The FSM never sees `Room`; agents never see `Match`.

### Wire types (per-seat projection)

`game.Match` is **never** serialized to a client. The projection layer builds a `Snapshot` whose shape differs from the internal types — so leaking an opponent's hand isn't a forgotten redaction, it's structurally impossible (no field exists to populate).

```go
// internal/protocol/outbound.go

type Snapshot struct {
    MatchID      string
    Stage        game.Stage
    State        game.StateID
    ActorSeat    uint8
    Pots         Pots
    Muestra      *game.Card
    YourSeat     uint8
    You          SelfView           // includes hand
    Opponents    []OpponentView     // hand intentionally absent
    ValidActions []game.ActionKind  // legal actions for *this* player right now
    Events       []game.Event       // public events since last snapshot (advisory)
}

type SelfView struct {
    Name   string
    Chips  int
    Hand   []game.Card   // visible only to its owner
    Played []game.Card
    Folded bool
    BetThisRound int
}

type OpponentView struct {
    Seat        uint8
    Name        string
    Chips       int
    CardCount   int           // remaining cards in hand (count, not contents)
    Played      []game.Card   // face-up, public; retained after fold (greyed by client)
    Folded      bool
    BetThisRound int
    // No Hand field. By design.
}
```

Fields explicitly **excluded** from any projection — these are server-only:

- `Match.Deck` — knowing remaining deck contents reveals opponents' hands by elimination.
- `Match.History` — kept for audit/replay; not shipped to clients. If exposed later for replays, must be filtered through the same projection per viewer.
- Other players' un-played `Hand` cards — reduced to `CardCount`.
- Undeclared envido scores during `Announcing` — only entries already announced are projected.

---

## 5. FSM Design

The FSM matches the spec in [fsm.md](fsm.md). It is implemented with a `State` interface and one struct per state. Pattern follows [example/](example/) (back-reference to `Match`, transitions by reassigning `CState`).

### States

| State            | Who acts            | Allowed actions                                  |
|------------------|---------------------|--------------------------------------------------|
| `Playing`        | `ActorSeat`         | PlayCard, RaiseTruco, RaiseEnvido (pre-flop only), Fold |
| `TrucoBetting`   | `ActorSeat`         | Check (in some cases), Call, Raise, Fold         |
| `EnvidoBetting`  | `ActorSeat`         | Check, Call, Raise, Fold                         |
| `Announcing`     | `ActorSeat`        | Announce(score), Fold ("son buenas")             |
| `End`            | none                | (terminal — match over; reached only when one player has all chips) |

### State Interface

```go
// internal/game/fsm/state.go
type State interface {
    StateID() StateID
    ValidActions(m *Match, seat int) []ActionKind
    Apply(m *Match, a Action) ([]Event, error)
}
```

`Apply` is responsible for:
1. Validating the action is legal in this state for this seat.
2. Mutating `Match`.
3. Reassigning `m.CState` if the action triggers a transition.
4. Returning a slice of `Event` describing what happened (for projection/broadcast).

### Seating and turn order

Trucker supports 2–9 players. Seats are numbered anticlockwise. Each hand has a dealer; positions are assigned anticlockwise from the dealer per standard poker convention:

| N | Roles (anticlockwise from Dealer)                                |
|---|------------------------------------------------------------------|
| 2 | Dealer (also SB), BB                                             |
| 3 | Dealer, SB, BB                                                   |
| 4 | Dealer, SB, BB, UTG                                              |
| 5 | Dealer, SB, BB, UTG, CO                                          |
| 6 | Dealer, SB, BB, UTG, UTG+1, CO                                   |
| 7 | Dealer, SB, BB, UTG, UTG+1, HJ, CO                               |
| 8 | Dealer, SB, BB, UTG, UTG+1, UTG+2, HJ, CO                        |
| 9 | Dealer, SB, BB, UTG, UTG+1, UTG+2, UTG+3, HJ, CO                 |

**Action order:**

- **Pre-flop (the opening `TrucoBetting`, before any card is played):** first to act is the seat *after* BB — i.e. UTG when N≥4, the dealer when N=2 or 3. Action proceeds anticlockwise; BB acts last.
- **Post-flop (any round once a card has been played, including all `Playing`, mid-hand `TrucoBetting`, `EnvidoBetting`, `Announcing`):** first to act is SB; action proceeds anticlockwise; **dealer always acts last.**
- **Heads-up (N=2):** dealer = SB. Pre-flop the dealer acts first; post-flop the dealer acts last.

Dealer rotates one seat anticlockwise after each settled hand.

### Stages vs States

- **Stage** is *where* in the hand we are (`PreFlop`, `Hand1`, `Hand2`, `Hand3`, `Settled`).
- **State** is *what kind of action* we expect next (`Playing`, `TrucoBetting`, etc.).

A single hand walks through stages while bouncing between states:

```
PreFlop:
    TrucoBetting (blinds posted) → ... matched ... → Playing
    └─► any player may raise envido any time → EnvidoBetting → Announcing → back to TrucoBetting/Playing

Hand1: Playing → (first card from each non-folded player) → trick winner recorded
    └─► any actor may raise → TrucoBetting → resolved → back to Playing
Hand2: same
Hand3: same

Hand ends (last fold, or last card of Hand3):
    settlement runs inside the closing Apply call:
        resolve tricks (incl. triple parda) → award MainPot, EnvidoPot
        → if ≥2 players have chips: StartHand() → back to TrucoBetting in PreFlop
        → else: State = End, Stage = Settled, GameOver
```

### Game flow (canonical happy path)

1. **PreFlop opens** in `TrucoBetting`. SB and BB seats post blinds. The BB-payer is also obliged to post the envido BB.
2. Each non-folded player (anticlockwise from UTG) acts: check (if no raise above their committed amount), call, raise, or fold.
3. Once all live players have matched the current bet *and* every player has acted since the last raise, the betting round closes.
4. State transitions to `Playing`. Stage advances to `Hand1`.
5. At any point during `PreFlop` `Playing`, a player may `RaiseEnvido`, transitioning to `EnvidoBetting`. After that round resolves and matching bets are placed, transition to `Announcing`. Each non-folded player declares their envido score (or folds with "son buenas"). Envido pot is locked. Return to whatever stage we were in.
6. During `Hand1`/`Hand2`/`Hand3` `Playing`, any player may `RaiseTruco` instead of playing a card. This transitions to `TrucoBetting`. Resolution returns to `Playing`.
7. After all three tricks (or all-but-one fold), settlement runs (see below).

### Ending a hand

`End` is **never reached by an explicit player action** — there are no actions to dispatch to it. Instead, the action that *causes* the hand to end (the last fold, or the third trick's final card) detects this condition inside its own `Apply` and runs settlement before returning. Settlement is a single atomic step inside one `Apply` call:

1. Resolve trick winners via `rules/trick.go`, including triple parda rules. Folded players' cards lose value (next-best wins their tricks).
2. Award `MainPot` to truco winner(s).
3. Award `EnvidoPot` to envido winner — **only if** they did not fold the truco hand (per rules: must show cards to claim).
4. Emit `TrickWon`, `HandWon`, `PotAwarded` events.
5. **If at least 2 players still have chips:** rotate dealer, call `Match.StartHand()` which reshuffles, deals, posts blinds, and re-enters `TrucoBetting` in `PreFlop`. Emit `NewHandStarted`, `BlindsPosted` events. The match is now ready for the next action.
6. **Otherwise** (one player has all chips): set state to `End`, set `Stage = Settled`, emit `GameOver`. No further actions accepted.

So a single `Apply` call may return events spanning "you folded → here's who won this hand → here are the new blinds for the next hand." The room broadcasts; clients render. The room loop never needs special "advance to next hand" logic — that's the FSM's job.

`End` itself is the terminal state for the entire match, not for one hand.

### What goes where

| Concern                                        | Location                             |
|------------------------------------------------|--------------------------------------|
| Card ranking for trick resolution              | `internal/game/rules/hierarchy.go`   |
| Envido score from a hand                       | `internal/game/rules/envido.go`      |
| Flor detection                                 | `internal/game/rules/flor.go`        |
| Trick winner / triple parda                    | `internal/game/rules/trick.go`       |
| Whether an action is legal *now*               | per-state `ValidActions` / `Apply`   |
| State transitions                              | per-state `Apply`                    |
| Hand-end detection + settlement                | inside the closing action's `Apply`  |
| Pot distribution                               | `Match.settle` (called by closing `Apply`) |
| Blind posting                                  | `Match.StartHand`               |
| Reconnect / session                            | `internal/server/session.go`         |
| Hiding opponents' hands from a player's view   | `internal/protocol/projection.go`    |

---

## 6. Concurrency & Message Flow

```
Client A ─WS─►  Agent A ──┐
                          ├──► Room.Inbox ──► Room loop ──► state.Apply(match, action)
Client B ─WS─►  Agent B ──┤                       │              │
                          │                       ▼              ▼
Client C ─WS─►  Agent C ──┤                  match mutated   []Event
                          │                       │              │
Client D ─WS─►  Agent D ──┘                       └──► project per seat
                                                              │
              Agent X.Send ◄── encoded JSON view per seat ────┘
              Client X ◄─WS─ Agent X
```

### Room loop

```go
func (r *Room) Run() {
    ticker := time.NewTicker(time.Second)
    defer ticker.Stop()

    for {
        select {
        case msg := <-r.Inbox:
            action, err := protocol.ParseAction(msg.Payload, msg.PlayerID)
            if err != nil {
                r.sendErrorTo(msg.PlayerID, err)
                continue
            }
            events, err := r.Match.Apply(action)
            if err != nil {
                r.sendErrorTo(msg.PlayerID, err)
                continue
            }
            r.broadcast(events)

        case <-ticker.C:
            if expired := r.Match.CheckTimers(); expired != nil {
                r.broadcast(expired)
            }

        case <-r.Done:
            return
        }
    }
}

func (r *Room) broadcast(events []game.Event) {
    for _, agent := range r.Agents {
        seat := r.Match.SeatOf(agent.PlayerID)
        view, err := protocol.Project(r.Match, seat, events)
        if err != nil {
            // Projection is a pure transformation of internal types into wire
            // types. A failure here is a programmer bug (bad shape, marshal
            // panic), not a runtime condition we can recover from.
            panic(fmt.Errorf("projection failed for seat %d: %w", seat, err))
        }
        select {
        case agent.Send <- view:
        default: // slow client; drop the frame, the next snapshot will catch them up
        }
    }
}
```

The room is the only writer of `Match`. No locks needed because there's only one goroutine touching it. **Projection errors panic** — they signal a bug, not a recoverable condition. Backpressure on the per-agent `Send` channel is recoverable: we drop the current frame and rely on the next snapshot to bring the client back in sync.

### Lobby and Sessions

The lobby is server-rendered via HTMX.

- **Identity Capture:** The first visit to `/` redirects to a name form if no session cookie exists. On submission, the server issues a UUID-based session cookie and stores `{SessionID → PlayerID, Name}`.
- **Lobby Polling:** `/lobby` returns an HTML table of active rooms, polled every 3s via `hx-trigger="every 3s"`.
- **Room Join:** `/rooms/{id}` renders the room layout. Empty seats are "Sit" buttons.
- **Sit → WS Handoff:** The room page opens a WebSocket in spectator mode. Clicking "Sit" sends a `SeatRequest` action over the WS. If successful, the spectator is promoted to a player at that seat.
- **Mid-hand Join:** A player who sits mid-hand remains a spectator (with no cards) until the next `StartHand`. The UI displays a "Waiting for next hand" status.

### Reconnect / Disconnect

- **WS drops mid-turn:** No immediate auto-fold. The agent's read pump exits and removes the agent from `Agents`, but the player's `PlayerState` (chips, hand, bets) remains intact in `Match`. The action timer continues to run.
- **Reconnect within turn timeout:** The new WS resolves the same `PlayerID` via session token, registers a fresh `PlayerAgent`, and the room sends the current snapshot. The player resumes their seat with state untouched.
- **Reconnect after turn timeout:** The timer-driven auto-action (handled by `Match.CheckTimers`) has already fired — typically a fold for a betting state. Their hand is forfeit; chips already committed stay in the pot. They reconnect as a chipped-but-folded player and wait out the hand; they take a normal seat at the next `StartHand`.

The exact timeout duration and the auto-action policy per state (auto-fold vs. auto-play-lowest-card in `Playing`) is **deferred to Phase 3** — it depends on UX feel and is easy to tune without architectural change.

---

## 7. Communication Protocol

### Client → Server

```json
{ "action": "play_card",   "payload": { "card": { "suit": "espada", "rank": 1 } } }
{ "action": "check" }
{ "action": "call" }
{ "action": "raise",       "payload": { "amount": 50 } }
{ "action": "fold" }
{ "action": "ask_envido",  "payload": { "amount": 50 } }
{ "action": "announce",    "payload": { "score": 33 } }
{ "action": "sit",         "payload": { "seat": 0 } }
```

### Server → Client

One envelope: a full personalized `Snapshot` (see §4 wire types). The client renders entirely from it; it does not patch deltas.

Example snapshot for the player at seat 0 while seat 2 is acting:

```json
{
  "type": "STATE_UPDATE",
  "match_id": "abc123",
  "stage": "Hand1",
  "state": "Playing",
  "actor_seat": 2,
  "valid_actions": [],
  "pots": { "main": 150, "envido": 40 },
  "muestra": { "suit": "espada", "rank": 1 },
  "your_seat": 0,
  "you": {
    "name": "Diego",
    "chips": 800,
    "hand": [
      { "suit": "basto", "rank": 3 },
      { "suit": "oro",   "rank": 7 }
    ],
    "played": [],
    "folded": false,
    "bet_this_round": 50
  },
  "opponents": [
    { "seat": 1, "name": "Ana",  "chips": 720, "card_count": 2, "played": [], "folded": false, "bet_this_round": 50 },
    { "seat": 2, "name": "Bob",  "chips": 650, "card_count": 3, "played": [], "folded": false, "bet_this_round": 50 },
    { "seat": 3, "name": "Cara", "chips": 900, "card_count": 1, "played": [{"suit":"copa","rank":7}], "folded": false, "bet_this_round": 50 }
  ],
  "events": [
    { "kind": "CardPlayed", "seat": 3, "card": { "suit": "copa", "rank": 7 } },
    { "kind": "TurnAdvanced", "seat": 2 }
  ]
}
```

When the same snapshot is sent to seat 2 (the actor), `valid_actions` becomes e.g. `["play_card", "raise", "fold"]` and the `you` block is rebuilt from seat 2's perspective.

Errors travel separately and never carry game state:

```json
{ "type": "ERROR", "code": "invalid_action", "message": "not your turn" }
```

### `valid_actions` semantics

`valid_actions` is **this player's** legal actions right now. It is `[]` whenever it is not their turn. The UI uses it directly to render buttons — the client never infers legality from `state`/`stage`. The actor's seat is exposed separately as `actor_seat` for spectator UI (e.g., highlighting the active player). This avoids a class of client-side bugs where the UI shows actions a player doesn't actually have.

### State vs events

`STATE_UPDATE` always carries a complete `Snapshot`. The client's render is a function of the latest snapshot only — there is no delta application. `events` is **advisory**: it exists to drive transient UI (animations, sound, highlights for "the trick was won by seat 2"). A client that ignores `events` entirely will still display the correct game state; it will only be missing animations.

This split matters for two reasons:

- **Reconnect is trivial.** A fresh snapshot fully rebuilds the UI; the client doesn't have to replay missed events.
- **Events can be added freely.** New event kinds don't break clients — unknown kinds are simply ignored. State shape changes are the only breaking changes.

---

## 8. Implementation Phases

Each phase is independently testable and ships a working artifact.

| # | Phase                       | Ships                                      |
|---|-----------------------------|--------------------------------------------|
| 1 | [Cards & Rules](task/phase_1.md) | Pure rules package, >90% test coverage     |
| 2 | [FSM](task/phase_2.md)           | Headless game engine driveable via `Apply` |
| 3 | [Hub & Transport](task/phase_3.md) | WebSocket-backed Room running real games   |
| 4 | [Protocol & Projection](task/phase_4.md) | Snapshot type + per-seat redaction |
| 5 | [Lobby (HTMX)](task/phase_5.md)  | Web UI for creating/joining rooms          |
| 6 | [Table UI (Alpine.js)](task/phase_6.md) | Reactive game-table UI                     |
| 7 | [Polish](task/phase_7.md)        | Timers, spectator, replay, Docker          |

---

## 9. Open Questions

These are intentional ambiguities to resolve as implementation progresses. Listed here to avoid premature commitment.

- **Muestra:** Argentine truco has no muestra. Plan supports it via `Match.Muestra *Card`. Default off; configurable per room.
- **Side pots when a player is all-in:** Required for poker-style betting with uneven stacks. Handled by `PlayerState.CommittedThisHand` and `Match.settle` (Phase 2).
- **Turn timer policy:** How long a player has to act, and what `Match.CheckTimers` does on expiry (auto-fold? auto-play-lowest-card in `Playing`? differs by state?). Deferred to Phase 3 — UX-driven, no architectural change required to tune.
- **Per-hand bet bookkeeping.** `PlayerState.BetThisRound` only tracks the current round. Chips committed in earlier rounds of the same hand are absorbed into `MainPot` without per-player attribution — fine for the standard pot, **insufficient for side pots when a player goes all-in**. Tied to the "Side pots" open question in task.md §9; revisit when we tackle uneven stacks.
- **FSM ↔ turn-timer linkage.** `Match.CheckTimers` is declared and the room calls it on its 1s ticker, but the per-state timeout duration and the auto-action policy on expiry (auto-fold vs. auto-play-lowest-card in `Playing`, etc.) are not specified. Deferred to Phase 3 — listed as an open question in task.md §9.
