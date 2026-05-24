# Trucker — Architecture Analysis

A sweeping read of the current backend (`internal/game`, `internal/hub`, `internal/protocol`, `internal/server`, `internal/bot`) and the htmx/Alpine frontend (`web/templates`, `web/static`). Goal: identify what to keep, what to simplify, and what to refactor before Phase 9 (UY variant) and the upcoming auth / admin / payments work.

---

## 1. The shape of the system today

```
internal/card        ← pure types (Card, Suit, Rank, TrickResult, UY transform)
internal/game/rules  ← pure functions (TRUCO power table, TrickWinner, Score, HasFlor, FlorScore)
internal/game        ← Match struct + FSM (TrucoBetting / Playing / EnvidoBetting / End) + Action/Event
internal/protocol    ← inbound JSON → Action, outbound Match → per-seat Snapshot
internal/hub         ← Room (per-room goroutine), Hub (room registry), bot wiring, replay writer
internal/bot         ← Brain interface + 4 implementations (Semi / Smart / Bluffer / Aggressive)
internal/server      ← HTTP handlers, WS upgrade, in-memory session store
cmd/server           ← main()
web/templates        ← Go html/template; one big room.html with inline Alpine
web/static           ← store.js (Alpine `$store.game`), anim.js, vendored htmx/alpine/tailwind
```

Imports flow one way (`card → rules → game → protocol → hub → server`). No cycles, no DI containers, no event buses. The server is authoritative; clients only see [internal/protocol/projection.go](internal/protocol/projection.go).

### Domain core (good)

- `Match.Apply(Action)` is the **only mutator**, delegating to the current `State`. This is the right shape and is paying off.
- `rules/` is a pure-function package — easy to test, no FSM coupling, no I/O.
- `internal/card` correctly hosts shared types so neither `game` nor `rules` owns them.
- Append-only `History []Action` is enough to replay any hand; settlement events are derivative.
- The bot sees only what the snapshot exposes ([internal/bot/bot.go:147](internal/bot/bot.go#L147) `buildView`) — structural cheat prevention, no enforcement needed.

### Edges (good)

- Goroutine-per-room ([internal/hub/room.go:73](internal/hub/room.go#L73)) with a single Inbox channel; the room goroutine owns all `Match` mutation and `agents` map writes. No locks needed inside Match.
- WS read/write pumps in [internal/hub/agent.go](internal/hub/agent.go) follow the standard gorilla pattern.

---

## 2. What's over-engineered

### 2.1 `EnvidoScore` encoding (six ranges in one `uint8`)

[internal/game/event.go:45-76](internal/game/event.go#L45-L76) encodes:

| range   | meaning            |
| ------- | ------------------ |
| 0–33    | declared score     |
| 100–133 | "son buenas"       |
| 199     | flor (no detail)   |
| 200–254 | flor with points   |
| 255     | undeclared         |

**Only 0–33 and 200–254 are ever produced by the server** ([internal/game/envido_bet.go:174-180](internal/game/envido_bet.go#L174-L180)). The `IsSonBuenas`/`EnvidoFlor=199` branches are dead — there is no announcement orbit; auto-announce skips that whole protocol.

Yet the client [web/static/store.js:84-109](web/static/store.js#L84-L109) `_interpretEnvidoScore` knows the full encoding. The leak of an unused encoding into the wire schema costs us mental overhead every time we touch the projection.

**Recommendation:** collapse to either two ints (`points int, isFlor bool`) or a small struct. Delete the `Announce` `ActionKind`, `Action.Score` field, `EvAnnounced.Score`, and the `IsSonBuenas` branch — they reference an `AnnouncingState` ([internal/game/envido_bet.go:10](internal/game/envido_bet.go#L10) comment) that doesn't exist.

### 2.2 Defensive `Announce` paths in bots

Three brains ([brain_semi.go:122-127](internal/bot/brain_semi.go#L122-L127), [brain_bluffer.go:140-145](internal/bot/brain_bluffer.go#L140-L145), [brain_aggressive.go:85](internal/bot/brain_aggressive.go#L85)) all check `contains(view.ValidActions, game.Announce)`. The server **never** emits `Announce` in `ValidActions`. This is "future-proof" code for a feature that was deliberately replaced by auto-announce. Delete.

### 2.3 `PlayerState.TrucoActed` is purely UI

`TrucoActed` ([internal/game/player.go:20](internal/game/player.go#L20)) is set after every truco action, reset between rounds, and **never read by close-condition logic**. Only the projection reads it ([internal/protocol/projection.go:60](internal/protocol/projection.go#L60)) to drive a UI badge ("called $X" vs "..."). It's the same information as `BetThisRound >= CurrentBet`, so it's redundant state living on the domain model. **Derive in the projection, drop the field.**

### 2.4 `web/static/i18n.js` is from a different framework

[web/static/i18n.js](web/static/i18n.js) imports `vue` and `pinia` and `date-fns/locale`. It is never loaded by [web/templates/layout.html](web/templates/layout.html). It looks like leftover scaffolding. **Delete.** (Same for [web/static/anim.js](web/static/anim.js) — `cardPlay` is a noop and `toast` is unused; pick one: implement or remove.)

### 2.5 `PlayerState.activeHand()` and `PlayerIDString()`

[internal/game/player.go:27](internal/game/player.go#L27) `activeHand()` is unused outside maybe tests. [player.go:4](internal/game/player.go#L4) `PlayerIDString(int)` is a oddly-shaped helper that turns an int into a rune-as-string — almost certainly dead. Audit and trim.

### 2.6 Four close conditions in `TrucoBettingState`

[internal/game/truco_bet.go:124-157](internal/game/truco_bet.go#L124-L157) has conditions **A/B/C/D** for closing a betting round, each guarding edge cases (BB-as-last-actor, voluntary raise, frozen-BB-folded, raiser-all-in). The intent is sound but the code reads as four bug fixes stacked on top of each other.

The underlying invariant is simpler: "the round closes when every chip-holding active player has called the current bet AND the action has had a chance to come back to whoever last raised (or to BB in the no-raise pre-flop case)." One predicate can encode that; collapsing A–D into a single `bettingRoundClosed()` would remove ~30 LOC and the cognitive cost of remembering which case applied.

### 2.7 `match.go` is a god-file (837 LOC)

It contains: constructor, FSM bind, blinds, seating, auto-actions, transitions, settle, pot distribution (main + side + envido), match advancement, UY transform, helpers. The settlement chain (`settle → awardMainPot → awardEnvidoPot → advanceMatch`, ~250 LOC) is its own concern — extract into `internal/game/settle.go`. `CheckTimers` and `lowestCardInHand` are auto-action machinery — also self-contained.

After extraction `match.go` should be ~300 LOC: the struct, constructor, `Apply`, `StartHand`, blind posting, seat-cursor helpers.

---

## 3. What has too much state encoded

### 3.1 The `preEnvido*` snapshot is a state-stack hack

[internal/game/match.go:48-55](internal/game/match.go#L48-L55) saves 6 fields when envido opens, and [internal/game/envido_bet.go:191-238](internal/game/envido_bet.go#L191-L238) restores them. It works, but it's a manual continuation. The truth is **envido interrupts truco** — that's a stack of states. Today the FSM has no concept of a return; the return is encoded as ad-hoc fields on Match.

This will hurt Phase 9: the UY pre-flop has *three* sequential betting orbits (envido pre-flop, truco pre-flop, post-muestra envido) plus the existing mid-hand envido interrupt. The current pattern would mean another 6–10 saved fields.

**Recommendation:** bundle the snapshot into a struct (`type BettingRoundSnapshot struct { CurrentBet, LastRaiserSeat int; BetsBySeat []int; ActorSeat uint8; ReturnTo StateID; Stage Stage }`) and let `EnvidoBettingState` own a `*BettingRoundSnapshot`. That's one field, not six. If you go further, model it as a `[]BettingRoundSnapshot` stack on Match — then Phase 9's nested suspensions cost nothing.

### 3.2 `Stage` × `StateID` cross-product is silently load-bearing

[internal/game/stage.go](internal/game/stage.go) has two enums: `Stage` (PreFlop/Hand1/Hand2/Hand3/Settled) and `StateID` (Playing/TrucoBetting/EnvidoBetting/End). The valid combinations are:

| Stage   | StatePlaying | StateTrucoBetting    | StateEnvidoBetting       | StateEnd |
| ------- | ------------ | -------------------- | ------------------------ | -------- |
| PreFlop | —            | pre-flop blind round | envido-from-pre-flop     | —        |
| Hand1   | trick 1      | mid-hand truco raise | envido-mid-trick-1       | —        |
| Hand2   | trick 2      | mid-hand truco raise | —                        | —        |
| Hand3   | trick 3      | mid-hand truco raise | —                        | —        |
| Settled | —            | —                    | —                        | hand done|

Some branches read both ([truco_bet.go:128](internal/game/truco_bet.go#L128) checks `m.Stage == PreFlop` to decide close logic). This is OK conceptually (FSM mode + game-phase), but every consumer must know the cross-product. Document it once in a comment, and consider whether `StateTrucoBetting + Stage=PreFlop` and `StateTrucoBetting + Stage=HandN` should actually be two states (`StatePreFlopBlind`, `StateMidHandTrucoRaise`) — they have **different close conditions** and **different transition targets**.

### 3.3 `AskEnvidoOpen` and `EnvidoSettled` are derivable

`AskEnvidoOpen` is true iff envido hasn't opened yet AND `Stage <= Hand1`. `EnvidoSettled` is the inverse. Today both exist as fields plus they're set/cleared at different sites. Replace with a single `m.envidoState` enum or method: `EnvidoPhase() {Available, Open, Settled}`.

### 3.4 `envidoWinnerHand []Card` lives on Match for no good reason

[internal/game/match.go:60](internal/game/match.go#L60) stores the winner's full hand to emit `EvEnvidoReveal` in `settle()`. It can be recomputed at emit time from `m.Players[m.envidoWinnerSeat].Played + .Hand`. One less field with a hand-scoped lifetime to remember to reset.

### 3.5 Frontend leaks: rule math computed client-side

[web/templates/room.html:262-272](web/templates/room.html#L262-L272) computes `maxBet`, `callAmount`, `raiseMin`, `raiseMax` from the snapshot. The rule for raiseMin is hardcoded: "BB if envido, else `maxBet + BB`". For Phase 9's UY rules (post-muestra envido allows check, pre-flop envido is forced), this duplication will balloon.

`protocol.ActionInfo` already has a `Payload json.RawMessage` field ([outbound.go:46](internal/protocol/outbound.go#L46)) that is **always nil today**. This is the obvious place to ship `{min, max}` per raise action. The client should not know what BB means for sizing; it should render whatever the server allows. Filling this field is a low-risk refactor that pays a recurring dividend.

### 3.6 Client-only `revealedHands` map relies on event ordering

[web/static/store.js:179-189](web/static/store.js#L179-L189) keeps a `revealedHands` keyed by seat, cleared on `NewHandStarted`. This works because `EvEnvidoReveal` arrives in the same batch as `EvHandWon` and gets cleared by the next batch's `NewHandStarted`. It's fragile (reorder events, change settle to emit them later, and the client desyncs). Push the lifetime into the snapshot: a `seat.revealed_hand []Card` field that the server zeros on next hand. The client renders, not bookkeeps.

### 3.7 `time.AfterFunc(3s)` for envido resume is coupled to frontend toast timings

[internal/hub/room.go:172-180](internal/hub/room.go#L172-L180) schedules `MsgResumeEnvido` after a 3-second delay so the UI has time to show the announcement toasts (frontend uses 3500ms in [store.js:115](web/static/store.js#L115)). Two systems, two magic numbers.

Cleaner: a real `StateAnnouncing` (or `StateEnvidoReveal`) short-lived state. The server emits the announcements and stays in that state until either a timer fires *or* a client signal. The duration can be projected (`snap.deadline`) and the frontend just renders. No `EnvidoSettled` boolean, no time coupling.

---

## 4. Layer boundaries that are mixed up

### 4.1 `Match.Apply` special-cases `Sit`

[internal/game/match.go:225-227](internal/game/match.go#L225-L227): `if a.Kind == Sit { return m.ApplySit(a) }`. Sitting bypasses the FSM entirely; the current `CState` doesn't get a chance to validate. That's by design (you can sit while waiting), but the result is that "Match has 4 states + Sit" — Sit is a hidden fifth code path. A dedicated `StateWaiting` (entered when seated count < 2) would absorb Sit and clean up `if m.ActorSeat == 255` checks.

### 4.2 Bot sit retry logic lives in the bot, not the protocol

[internal/bot/bot.go:71-82](internal/bot/bot.go#L71-L82): on `ERROR` while not seated, the bot increments `nextSeat` and resends Sit. Two coupling smells: (a) the bot relies on getting an `ERROR` rather than a structured "seat taken" reply; (b) the room could have offered an open seat in the snapshot. Phase 9 admin features ("kick out / add bots") will revisit this. Consider an `AvailableSeats []uint8` field on Snapshot.

### 4.3 `Hub.spawnBots` reaches into Room's channels directly

[internal/hub/hub.go:107-125](internal/hub/hub.go#L107-L125) wires a closure that writes to `r.Inbox` directly to act as the bot's "send to room". This couples the hub to Room internals. With auth/admin coming, an `Agent` interface (`PlayerID() string; Send(payload []byte); Close()`) implemented by both `*PlayerAgent` (WS-backed) and `*BotAgent` (channel-backed) would clean this up. Room only knows agents, not how they're powered.

### 4.4 Action parsing and protocol both speak the same vocabulary twice

[internal/bot/bot.go:215-237](internal/bot/bot.go#L215-L237) `actionKindStr` is a copy of [internal/protocol/outbound.go:103](internal/protocol/outbound.go#L103) `actionKindString`. Same for `parseActionKind`. The bot is in-process — it could call protocol helpers directly. Two copies will drift (Phase 9 adds `FoldEnvido`; both must be updated).

### 4.5 The web templates mostly bypass Go's templating

The room page renders a static shell then hands control to Alpine ([room.html](web/templates/room.html) reads `$store.game.snapshot` for everything). Server-side templating is used only for layout/auth wiring. That's a fine architecture, but `lobby.html` *does* render server-side via HTMX polling (`hx-get="/lobby/rooms" hx-trigger="every 3s"`). The split is reasonable; just be aware that the room page is effectively a SPA in templated clothing.

The bigger issue is **inline Alpine logic density in `room.html`**: the betting controls component is ~130 lines of inline `x-data` ([room.html:252-301](web/templates/room.html#L252-L301)). It owns raise math, action send routing, button labels. This is a Vue/React component-sized chunk inside a template. **Extract into [store.js](web/static/store.js) as a second store** (`Alpine.store('table', { raiseAmount, raiseMin, ... })`) — keeps room.html down to layout/rendering.

---

## 5. The FSM: is it the right shape?

### Question posed in the brief: "Should we encode an envido state?"

There's already a `StateEnvidoBetting`. The missing state is **the announcement / reveal phase** (currently faked via `EnvidoSettled bool + 3s timer + auto-announce events`). Adding a `StateEnvidoReveal` (or rolling reveal into a "pause" state) would replace the timing hack and remove `EnvidoSettled`.

The other missing state is **Waiting** (seated count < 2). Today this is `ActorSeat == 255` plus a guard in `Apply`. A real state cleans up the `Sit` special case.

A `StateSettled` would be redundant — `Stage == Settled` already marks it, and Apply already rejects on it.

### Question: "Should the event system be more encompassing?"

Mostly yes. Today the same `Event` struct mixes:

- **Domain events** (CardPlayed, Raised, Called, Folded, PotAwarded, HandWon, Announced, EnvidoOpened, EnvidoReveal) — replay-worthy.
- **Transition signals** (TurnAdvanced, PhaseChanged, NewHandStarted, BlindsPosted, Dealt, PlayerSat, PlayerEliminated, Settled, GameOver, TurnTimedOut) — UI-only.

The replay layer ([internal/hub/replay.go:37-51](internal/hub/replay.go#L37-L51)) has to filter via `keepEvent()`. That filter is a smell: the kinds in the "kept" set are different *in kind* (pun intended) from the rest. Splitting into `DomainEvent` (persisted) and `TransitionSignal` (transient projection cue) would let replays be a pure consequence of `History []Action` and not a curated event log.

Lower priority than the above, but worth keeping in mind as authentication & persistence land.

### Question: "Is some state-full logic leaking to the frontend?"

Yes, four places:

1. **Raise sizing math** ([room.html:262-272](web/templates/room.html#L262-L272)) — should be server-emitted via `ActionInfo.Payload`.
2. **Envido score interpretation** ([store.js:84-109](web/static/store.js#L84-L109)) — the client knows the wire encoding's range semantics. Server should expose `{points, kind: "envido"|"flor"|"sonbuenas"}`.
3. **Reveal lifetime** ([store.js:179-189](web/static/store.js#L179-L189)) — see §3.6.
4. **Win/score toast ordering** ([store.js:122-141](web/static/store.js#L122-L141)) — frontend uses a `setTimeout(2000)` to interleave envido score toast and pot-award toast. That's a temporal hack the server's event ordering currently enables. Symptom of §3.7.

---

## 6. Concrete refactor plan (recommended order)

Each step is independent or only depends on its predecessor — small commits, no flag-gated big-bang.

1. **Delete dead code** (zero-risk warm-up): `web/static/i18n.js`, the `Announce`/`AnnouncingState` references (action kind, score field, bot branches), `PlayerState.activeHand`, `PlayerIDString` if confirmed unused, the stale envido-bet comment. Net: −150 LOC, +clarity.

2. **Server-side raise constraints**: populate `ActionInfo.Payload` with `{min, max}` for Raise / RaiseTruco / RaiseEnvido. Update [room.html](web/templates/room.html) to read from the payload instead of computing. This pays Phase 9 dividends (UY pre-flop bet sizing rules differ).

3. **Derive `TrucoActed` in projection**, drop the field. Replace `EnvidoSettled` and `AskEnvidoOpen` with a single `EnvidoPhase()` method. (~15 LOC removed, several mutation sites simplified.)

4. **Extract `internal/game/settle.go`**: move `settle`, `awardMainPot`, `awardEnvidoPot`, `advanceMatch` out of `match.go`. Match drops from 837 → ~500 LOC. Same logic, easier to find.

5. **Collapse the four close conditions in `truco_bet.go`** into one `bettingRoundClosed()` predicate. Run integration tests; if anything breaks we learn which edge case was actually load-bearing.

6. **Introduce `BettingRoundSnapshot` struct** to replace the 6 `preEnvido*` fields. Same logic; one field. Prepares the ground for Phase 9's nested suspensions.

7. **Add `StateEnvidoReveal`** (or `StateAnnouncing`): own the 3s pause server-side, project a `deadline` like any other state. Removes the `time.AfterFunc(3s)` hack and lets the frontend stop using `setTimeout` for toast interleaving.

8. **Snapshot `seat.revealed_hand []Card`** field; drop client `revealedHands` map.

9. **Re-encode `EnvidoScore`** as `{ Points int; Kind enum {Envido, Flor, SonBuenas} }`. Wire change; bumps `store.js`. Do this once before the UY variant lands, because UY adds pieza-envido scores that already stress the current `uint8` encoding.

10. **Extract `Agent` interface** so bots and WS clients use the same lifecycle. Useful for the admin panel (kick player, replace with bot, etc).

11. **Optional later**: split `Event` into `DomainEvent` (for History/replay) and `TransitionSignal` (transient projection cue). Lower priority — the current setup works, just smells.

---

## 7. Things to deliberately not change

- The pure-functions `rules/` package. Don't be tempted to fold it into `game/`.
- The single-goroutine-per-room model. It's the right granularity for a card game and lock-free domain logic comes free.
- The append-only `History []Action`. Replay reconstruction can stay a pure derivation.
- `internal/card` as the shared type root. The temptation to "DRY" it into `game/` would reintroduce import cycles.
- The four bot brains. They are isolated, each ~250 LOC, easy to delete or add. Refactoring them is brain-policy work, not architecture work.
- Server-side rendering of lobby/admin via HTMX polling. It's fine and matches the brief's HTMX + Alpine stack.

---

## 8. Advanced refactors (post-Phase 9, larger investments)

The §6 plan is incremental cleanup that any maintainer can pick up between feature work. This section describes the **destinations** that plan is implicitly pointing toward — four bigger structural moves that would each take 1–3 weeks but would compound for years afterward. None are required for Phase 9; all become noticeably more valuable once auth, payments, and persistent state are on the roadmap.

Order is by leverage, not urgency. Read these as "what does the codebase want to be" rather than "what to do next sprint."

### 8.1 Event sourcing — make history the source of truth, `Match` a projection

**Today**: `Match` is the truth; `History []Action` is incidental and `keepEvent()` ([replay.go:37](internal/hub/replay.go#L37)) filters domain events out of a mixed bag for replays. Settlement is a chain of side effects on `Match` fields; replays exist as a curated subset of those side effects.

**Destination**: `Apply(Action) -> []DomainEvent`, and `Match` is just `fold(events) -> State`. The event log is the canonical store; the in-memory struct is a cache. This is the same model Stripe, Kafka, and most banking ledgers use, because the same property — "what happened is immutable, what we know is derivable" — is exactly what payments and auth audits demand.

**What you'd gain**:
- **Persistence becomes append-only.** Crash recovery is `fold(diskEvents)`. No ORM, no migrations for state shape.
- **Replays are not a side feature** — they're the same machinery you use to recover a room.
- **Audit trail is automatic.** Every chip movement has a timestamped event. Required for any real-money setup.
- **Bug investigations are time-travel.** "What did the state look like at event 412?" → `fold(events[:412])`.
- **Schema evolution is honest.** Old events stay valid; you write a v1→v2 transformer. No silent field-meaning drift.

**Concrete migration sketch** (each step is independently shippable):

1. **Prerequisite**: do §6.11 first — split `Event` into `DomainEvent` and `TransitionSignal`. The current `keepEvent()` filter becomes a type distinction.
2. **Shadow fold**: write `func Fold(events []DomainEvent) *Match`. On every `Apply`, run `Fold(history)` in a goroutine and `reflect.DeepEqual` against the live Match. Log discrepancies. Run for a week; fix every divergence.
3. **Cutover**: switch the read path. Match is now constructed by folding. The old mutator methods stay (they emit events) but every read goes through the fold.
4. **Persist**: append each `DomainEvent` to a per-room log file or a Postgres `events` table (`room_id, seq, kind, payload, ts`). Recovery on startup: re-fold per room. Storage is trivial for a card game (~50 events per hand).
5. **Snapshot for speed**: every N hands, persist a state snapshot so fold-on-recovery doesn't scan the whole log. Standard event-sourcing cache pattern.

**Cost**: the discipline. Every domain change must be expressible as an event with no hidden side effects. No "set a flag for convenience"; no "in this case we also update X." That discipline is a feature long-term but a friction short-term.

**When not to do this**: if persistence stays in-memory forever and no money or accounts enter the system, this is overkill. The moment any of {payments, multi-server, audit, regulator} appears, this becomes a forcing function.

**What you can do today as preparation**: do §6.11 (split events). Stop adding side effects to mutator methods that aren't reflected in an emitted event. Treat the event list as a contract.

---

### 8.2 State as a sum type — collapse `Stage × StateID` and the `preEnvido*` smear

**Today**: there are two state dimensions ([§3.2](analysis.md)) — `Stage` (PreFlop/Hand1/Hand2/Hand3/Settled) and `StateID` (Playing/TrucoBetting/EnvidoBetting/End) — held together by your memory of which cells are valid. The data that belongs to a specific state (`preEnvidoCurrentBet`, `preEnvidoLastRaiser`, `preEnvidoBets`, `preEnvidoStateID`, `preEnvidoStage`, `preEnvidoActorSeat`, `OpenRaiserSeat`, `AskEnvidoOpen`, `EnvidoSettled`, `envidoWinnerSeat`, `envidoWinnerScore`, `envidoWinnerHand`) all live on `Match` with overlapping lifetimes.

**Destination**: each state variant owns exactly its own data. Match has *one* `State` field. The cross-product table in §3.2 becomes obsolete because each cell is either its own type or doesn't exist.

```go
type State interface{ isState(); apply(*Match, Action) ([]Event, error) }

type StateWaiting struct{}                            // <2 players seated
type StatePreFlopBlind struct {                       // pre-flop forced bet round
    Actor, LastRaiser Seat
    CurrentBet        Chips
}
type StateMidHandBetting struct {                     // mid-hand truco raise
    Actor, LastRaiser, OpenRaiser Seat
    CurrentBet                    Chips
    TrickIdx                      uint8
}
type StatePlaying struct {                            // card play
    Actor    Seat
    TrickIdx uint8
}
type StateEnvidoBetting struct {                      // envido orbit
    Actor, LastRaiser Seat
    CurrentBet        Chips
    Suspended         BettingRoundSnapshot            // was preEnvido*
}
type StateEnvidoReveal struct {                       // 3s announcement pause (was time.AfterFunc)
    Deadline time.Time
    Scores   map[Seat]EnvidoScore
    Resume   BettingRoundSnapshot
}
type StateSettled struct{}                            // hand done, awaiting next
type StateEnd struct{ Winner Seat }                   // match over
```

**What this kills**:
- `Stage` enum gone — there is no separate "phase" dimension; the state *is* the phase.
- `preEnvido*` fields gone — they were just the data of `StateEnvidoBetting`.
- `AskEnvidoOpen`, `EnvidoSettled` gone — derivable from the current state's type.
- `ActorSeat`, `CurrentBet`, `LastRaiserSeat`, `OpenRaiserSeat` no longer live on `Match` — they live on whichever state actually has them. Compiler tells you if you tried to read `OpenRaiserSeat` from `StatePreFlopBlind` (it doesn't exist).
- The `if m.Stage == PreFlop && ...` branches in [truco_bet.go:128-149](internal/game/truco_bet.go#L128-L149) become two separate `apply` methods on two separate types. §6.5 (collapse four close conditions) falls out for free.

**Concrete migration sketch**:

1. **Already in §6**: introduce `BettingRoundSnapshot` (§6.6) and `StateEnvidoReveal` (§6.7). These are the seeds — they prove the pattern in two specific places.
2. **Split `*TrucoBettingState` into `*PreFlopBlindState` and `*MidHandBettingState`.** Each has its own close condition; one is "BB acted with no raise OR orbit returned to raiser"; the other is just "orbit returned to OpenRaiser." Confusion gone.
3. **Push state-specific fields off `Match`.** `ActorSeat`, `CurrentBet`, `LastRaiserSeat` migrate onto the state struct that actually uses them. Projection reads them via a small accessor (`m.State.ActorSeat()` returning `OptSeat`).
4. **Remove `Stage`.** Every reader is either checking "are we in a pre-flop state" (now a type check) or "which trick are we on" (now `state.TrickIdx`).

**Cost**: this is the largest single refactor in the document. ~1–2 weeks for someone fluent in the code. The Go ergonomics of sum-types-via-interface aren't ideal (no exhaustive match), but you can paper over that with a `switch s := state.(type)` audit and a single `default:` that panics.

**When not to do this**: if §6's `BettingRoundSnapshot` + `StateEnvidoReveal` land cleanly and Phase 9 (UY) doesn't add more cross-product cells than expected, the current model may stay workable. Re-evaluate after Phase 9 — that variant is the stress test.

---

### 8.3 Replace sentinel integers with typed optionals

**Today**: the codebase has at least six distinct meanings encoded as magic integers:

| Sentinel             | Meaning                       | Where                                                          |
| -------------------- | ----------------------------- | -------------------------------------------------------------- |
| `255`                | no seat / unset actor         | `ActorSeat`, `LastRaiserSeat`, `OpenRaiserSeat`, `envidoWinnerSeat`, `handSBSeat`, `handBBSeat`, `nextActiveSeatAfter` return |
| `Parda = 255`        | trick was a tie               | [rules/trick.go:7](internal/game/rules/trick.go#L7)            |
| `Unresolved = 254`   | trick not yet played          | [rules/trick.go:9](internal/game/rules/trick.go#L9)            |
| `EnvidoUndeclared = 255` | no envido score yet       | [event.go:54](internal/game/event.go#L54)                      |
| `EnvidoFlor = 199`   | flor without point detail     | [event.go:55](internal/game/event.go#L55) (never emitted)      |
| `100–133`            | "son buenas"                  | encoded into `EnvidoScore` (never emitted)                     |

Two of those sentinels share the same value (`255`) but mean different things. Three are emitted by code that nothing reads. Every consumer must remember which 255 they're looking at, and every guard is an `if x == 255` / `if x != 255`.

**Destination**: explicit optionality at the type level, so the compiler tells you when you forgot the "nobody" case.

```go
// Domain types instead of bare uint8s
type Seat uint8
type Chips int64

// Optional values
type OptSeat struct { Seat Seat; OK bool }
func (o OptSeat) String() string { ... }
func NoSeat() OptSeat { return OptSeat{} }
func SomeSeat(s Seat) OptSeat { return OptSeat{Seat: s, OK: true} }

// Trick outcome as a tagged enum, not a sentinel-seat
type TrickOutcome struct {
    Kind   TrickOutcomeKind // Won | Parda | Unresolved
    Winner Seat             // only meaningful when Kind == Won
}

// Envido score with no encoding tricks
type EnvidoScore struct {
    Kind   EnvidoKind  // Envido | Flor | SonBuenas | Undeclared
    Points int         // 0..33 for Envido, 20..33 for Flor, 0 otherwise
}
```

**What this kills**:
- Every `if seat == 255` becomes `if seat.OK { ... }`. Forgetting to check is a compile error.
- The `255 / 254 / 199 / 100–133` lookup table in your head disappears. The type carries the meaning.
- Wire schema becomes self-describing (`{"kind": "flor", "points": 28}` instead of `200 + 28 = 228`). The frontend's `_interpretEnvidoScore` ([store.js:84-109](web/static/store.js#L84-L109)) shrinks to a switch on `kind`.
- `Chips` as a domain type catches mistakes that `int` won't (e.g. accidentally storing chips in a field that meant "seat index"). Costs nothing once payments land; can't easily retrofit later.

**Concrete migration sketch** (mechanical, can be done in slivers):

1. Declare `type Seat uint8`, `type OptSeat struct{...}`, `type Chips int64`. Add helpers (`Add`, `Sub`, `Min`, `IsZero`).
2. Migrate **one consumer at a time**. `m.ActorSeat uint8` → `m.ActorSeat OptSeat`. Find every read, decide whether `NoSeat()` is a real case there, fix as you go. Tests catch missed sites.
3. Replace `TrickResult.Winner uint8` with `TrickResult { Outcome TrickOutcome; Cards []Card }`. The `rules.Parda` and `rules.Unresolved` constants disappear.
4. Re-encode `EnvidoScore` as the struct above (this is §6.9 in the existing plan; just goes further by also removing `EnvidoUndeclared`).

**Cost**: pure mechanical churn. No new bugs introduced if you do it incrementally — the type signature change is the bug-finder. ~2–4 days spread across PRs.

**When not to do this**: never; this is pure quality-of-life and the pain only grows. The longer you wait, the more sites have to migrate. But it's not blocking anything, so it gets the lowest urgency.

---

### 8.4 One wire schema, both sides — stop duplicating the action/event vocabulary

**Today**: the action kind name `"play_card"` is spelled out in **five** places:

1. [protocol/inbound.go:23](internal/protocol/inbound.go#L23) — wire decode.
2. [protocol/outbound.go:104](internal/protocol/outbound.go#L104) `actionKindString` — wire encode for ActionInfo.
3. [bot/bot.go:217](internal/bot/bot.go#L217) `actionKindStr` — bot encodes its own actions.
4. [bot/bot.go:273](internal/bot/bot.go#L273) `parseActionKind` — bot decodes server's ValidActions.
5. [web/templates/room.html](web/templates/room.html) and [web/static/store.js](web/static/store.js) — frontend hand-codes the kind strings.

Same for event kinds (~20 of them, all duplicated). Same for state ID strings. Phase 9 adds `FoldEnvido`, `MuestraRevealed`, `UYEnvidoPreFlop`, `UYTrucoPreFlop` — that's **20 sites to update** for four new tokens.

The bot duplication is especially galling: the bot is *in-process*, so there is no reason whatsoever for it to redeclare the wire vocabulary. It can import directly from `protocol/`.

**Destination**: one place declares the vocabulary; everyone else imports or generates from it.

**Three levels of investment**:

**Option A — single Go source of truth (~1 day)**:

```go
// internal/protocol/schema.go
var ActionKinds = map[game.ActionKind]string{
    game.PlayCard:    "play_card",
    game.Check:       "check",
    game.Call:        "call",
    game.Raise:       "raise",
    game.Fold:        "fold",
    game.RaiseTruco:  "raise_truco",
    game.RaiseEnvido: "raise_envido",
    game.Sit:         "sit",
}
// inverse map built lazily; helpers Encode / Decode.
```

Both `inbound.go` and `outbound.go` use this map. The bot imports `protocol.ActionKinds` directly — deletes [bot/bot.go:215](internal/bot/bot.go#L215) and [bot/bot.go:271](internal/bot/bot.go#L271). Five sites collapse to two (Go + JS). Phase 9's `FoldEnvido` is one line.

**Option B — generate the JS side too (~2 days)**:

A small `cmd/gen-schema/main.go` walks `protocol.ActionKinds`, `EventKinds`, `StateIDs`, the `Snapshot` struct, and emits:

```typescript
// web/static/schema.d.ts (generated; do not edit)
export type ActionKind = "play_card" | "check" | "call" | "raise" | ...;
export type EventKind = "CardPlayed" | "Checked" | ...;
export interface Snapshot { match_id: string; stage: Stage; ... }
```

Add as a `go:generate` directive and a CI check that the file is up to date. Frontend now gets autocomplete for kind strings and a single source of truth for snapshot shape.

**Option C — schema-first (~1 week, not recommended for now)**:

A `protocol/schema.proto` or `schema.json` as the canonical artifact; Go and TS both generated. Overkill for a card game with one client; mention only for completeness.

**Recommendation**: Option A as a near-term cleanup (collapses 5→2 with no new tooling), Option B once the frontend grows or a second client appears (mobile, native, replay viewer). Option C if you ever ship an open public API.

**What this pairs with**: §6.2 (populate `ActionInfo.Payload` with constraints). Once the wire is doing real work — communicating affordances, not just labels — investing in the schema is justified. Until that lands, the wire is mostly opaque strings and the duplication cost is low.

**Cost**: Option A is ~half a day. Option B is ~2 days plus CI plumbing. Both are reversible.

**When not to do this**: if the wire vocabulary stops growing (no UY, no admin commands, no chat, no replays), Option A is enough and Option B is YAGNI. The trigger to escalate is "we're spelling the same kind in three+ places again."

---

## 9. Headline summary

The architecture is fundamentally sound: an authoritative server, a clean FSM, single-mutator `Apply`, layered packages with no cycles, and bots that structurally cannot cheat. The cracks are not architectural — they're **accumulated state on `Match`**, **rule knowledge that escaped into the frontend**, and **half-implemented features (announcement protocol, ActionInfo payload) whose ghosts still cost mental effort**.

Three biggest near-term wins (from §6), ranked by ROI:

1. **Populate `ActionInfo.Payload`** so the frontend stops doing rule math. Unblocks Phase 9.
2. **Extract `settle.go` and slim `match.go`**. The god-file is the single largest comprehension cost in the codebase.
3. **Replace the `preEnvido*` saved fields + 3s timer hack with a real `StateEnvidoReveal` and a `BettingRoundSnapshot` struct**. The Phase 9 UY pre-flop is going to nest two more orbits — make the model honest before then.

Everything else in §6 is incremental cleanup.

The §8 advanced refactors are the destinations the §6 plan is pointing toward. None are needed before Phase 9; each becomes noticeably more valuable once auth and payments land. The order of leverage:

1. **§8.2 sum-type states** — kills the `Stage × StateID` matrix and the `preEnvido*` smear in one move. The §6.6 + §6.7 work is the on-ramp.
2. **§8.1 event sourcing** — the right substrate for payments, audit, and multi-server. §6.11 (split events) is the prerequisite.
3. **§8.4 single wire schema** — Option A is half a day and pays back immediately; the higher options wait for a second client.
4. **§8.3 typed optionals** — pure quality-of-life; do it incrementally whenever a sentinel comparison annoys you.

The shortest meaningful sentence: **the codebase doesn't need a rewrite; it needs `Match` to stop accumulating, the wire to start carrying constraints, and the FSM to honestly model the states it's already pretending not to have.**
