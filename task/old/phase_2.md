# Phase 2 — FSM

The headless game engine. After this phase, you can drive a complete game by feeding `Action` values into `Match.Apply` and asserting on returned events. No network, no goroutines — pure state machine.

## Dependencies

- **Phase 1** — Cards, deck, and `internal/game/rules/` must be in place. The FSM consumes them but doesn't modify them.

## Required context

- [`../task.md`](../task.md) §4 (Core Types — `Match`, `PlayerState`, `Action`, `Event`, `Stage`, supporting types)
- [`../task.md`](../task.md) §5 (FSM Design — states, stages, seating, ending a hand)
- [`../fsm.md`](../fsm.md) — informal spec for the 5 states and transitions
- [`../example/`](../example/) — reference implementation. `match.go`, `playing.go`, `responding.go`, `announcing.go`, `end.go` show the back-reference + `bindStates` pattern. **Trucker differs: betting is poker-style (check/call/raise/fold) with separate truco-betting and envido-betting states; envido has an "all-or-nothing" announcement; flor strictly beats envido.**
- [`../trucker-reglas.md`](../trucker-reglas.md) — settlement rules (envido pot only paid if hand not folded; folded cards lose value; etc.)

## Goal

A `Match` struct + 5 FSM states such that:

```go
m := game.NewMatch(players, sb, bb)
m.StartHand()
events, err := m.Apply(game.Action{Kind: game.Call, Seat: 1})
// ...drive a full hand to completion...
```

…produces correct state transitions, correct pot awards, and correct events at every step.

## Tasks

1. **Types** (`internal/game/`)
   - `Match`, `PlayerState`, `Stage`, `StateID`, `EnvidoScore`, `TrickResult` (all per [`../task.md`](../task.md) §4)
   - `Action` struct with `Seat` field (server attaches before `Apply`)
   - `ActionKind` enum: `PlayCard`, `Check`, `Call`, `Raise`, `Fold`, `AskEnvido`, `Announce`, `Sit`
   - `Event` types: `CardPlayed`, `BetPlaced`, `Checked`, `Called`, `Raised`, `Folded`, `EnvidoOpened`, `Announced`, `TrickWon`, `HandWon`, `PotAwarded`, `BlindsPosted`, `NewHandStarted`, `PhaseChanged`, `TurnAdvanced`, `GameOver`, `PlayerSat`
   - `NewMatch(players []*PlayerState, sb, bb int) *Match` constructor
   - **Side Pots:** Ensure `PlayerState` has `CommittedThisHand int` to track total contribution for side pot calculation.

2. **FSM scaffold** (`internal/game/fsm/state.go`)
   - `State` interface: `StateID()`, `ValidActions(m *Match, seat int) []ActionKind`, `Apply(m *Match, a Action) ([]Event, error)`
   - Match field `CState State` and `bindStates()` helper (mirrors example pattern)
   - `Match.Apply(a Action) ([]Event, error)` delegates to `m.CState.Apply(m, a)`

3. **The five states** (`internal/game/fsm/`)
   - `playing.go` — `PlayingState`. Allowed: `PlayCard`, `Fold`, `RaiseTruco`; in `PreFlop` only also `RaiseEnvido`. Detects "third card of Hand3 just played" and triggers settlement.
   - `truco_bet.go` — `TrucoBettingState`. Allowed: `Check` (when nothing to call), `Call`, `Raise`, `Fold`. Tracks `LastRaiserSeat`; closes the round when action returns to that seat with no further raise. Detects "all-but-one folded" → settlement.
   - `envido_bet.go` — `EnvidoBettingState`. Same betting mechanics on `EnvidoPot`. Successful close → transition to `Announcing`. All-but-one fold → envido pot returned to last opener; resume previous state.
   - `announcing.go` — `AnnouncingState`. Each non-folded player declares envido (or "son buenas"). Flor declarations short-circuit the round in favor of flor-holder(s). **Crucial:** updates `m.ActorSeat` to the next undeclared player after each action. When all declared, transition back to whatever state was active before envido (typically `PreFlop` `TrucoBetting` or `Playing`).
   - `end.go` — `EndState`. Terminal: every action returns an error. Reached only when one player has all chips.
   - **Global Action:** `Sit` should be handled by all states (or by a common helper). If a seat is empty, assign the player to it. If mid-hand, set `Folded=true` so they don't get turns until the next `StartHand`. Emit `PlayerSat`.

4. **Hand lifecycle** (`internal/game/match.go`)
    - `Match.StartHand()`: rotate dealer anticlockwise, reshuffle, deal 3 cards per player, optionally set muestra, post blinds (SB + BB; BB also pays envido BB), set `ActorSeat` per Phase-1 seating rules, enter `TrucoBetting` in `PreFlop`. Emit `NewHandStarted`, `BlindsPosted`, `Dealt`. **Note:** `Dealt` event carries no card data; cards are only in `PlayerState.Hand`.
    - `Match.settle()`: call `rules/trick.go` to determine truco winner(s), award `MainPot` and distribute any side pots based on `CommittedThisHand`. Award `EnvidoPot` to envido winner only if they didn't fold. Handle triple parda split. Emit `HandWon`, `PotAwarded`. Then either call `StartHand()` for the next hand (≥2 players have chips), or transition to `EndState` and emit `GameOver`.
   - `settle()` is **called from inside the closing action's `Apply`** — never reached by an explicit player action. See [`../task.md`](../task.md) §5 "Ending a hand."

5. **Timer hook stub** (`internal/game/match.go`)
   - `func (m *Match) CheckTimers() []Event` — declared, returns nil. Real implementation in Phase 3 / Phase 7.

6. **History**
   - Append every accepted `Action` to `Match.History`. Marked "never projected" — Phase 4 enforces.

## Tests

All integration tests live in `internal/game/`. Tests should drive entire hands by sequencing `Apply` calls and asserting on resulting events + state.

Required scenarios:
- **Blind-only walkover:** 4 players, 3 fold pre-flop, BB takes the pot uncontested. SB and BB blinds awarded correctly.
- **Full envido round:** envido raised, called, all 4 players announce, winner takes envido pot. Then truco continues normally.
- **Envido fold-out:** envido raised, all opponents fold; envido pot returns to opener, state resumes.
- **Flor over envido:** one player has flor, declares it during `Announcing`, takes the envido pot.
- **Triple parda:** 3 distinct trick winners; pot splits 3 ways.
- **All-fold-but-one mid-hand:** one player wins by fold during Hand2 truco betting.
- **End-of-match:** a player loses last chip; state goes to `EndState`, `GameOver` emitted.

## Acceptance criteria

- `go test ./internal/game/...` passes all scenarios above.
- A test exists that drives a full multi-hand match (≥3 hands) via `Apply` calls.
- No package outside `internal/game/` is imported. The package compiles standalone.
- Every state's `ValidActions` is exhaustively tested for at least one example state.

## Gotchas

- **`Apply` is the *only* mutator.** Resist the urge to add helpers like `match.fold(seat)` that bypass `Apply`. Even if it's "convenient" — once you let one mutation through outside `Apply`, the FSM invariant is dead.
- **Settlement runs inside the closing `Apply` call.** A single `Apply` may return events spanning "you folded → here's who won → here are next-hand blinds." Don't fight this — it's how the room loop avoids special-casing hand transitions.
- **Out-of-turn raises are real.** During `PreFlop` `Playing`, any player may `RaiseEnvido`. Action's `Seat` carries who's acting; don't assume `ActorSeat` is the actor for envido raises.
- **Blinds must be posted before checking turn order.** SB and BB have committed chips before `ActorSeat` even matters. `BetThisRound` for those seats is non-zero from move 0.
- **Folded cards lose value retroactively.** If P2 won trick 1 then folds in Hand2, P2's trick-1 win is voided and the next-best card from trick 1 wins instead. `rules/trick.go` already handles this — make sure `settle` passes folded state correctly.
- **`StateID` vs `State` interface:** `StateID` is a `uint8` for serialization (`Match.StateID` field). The runtime `State` (interface satisfying struct) is `Match.CState`. Both must stay in sync.

## Open questions touched

- **Side pots / per-hand bet bookkeeping:** Tracking `CommittedThisHand` is mandatory from the start to allow for uneven stacks and all-ins. `Match.settle` must account for these tiers when awarding pots.
- **Muestra** ([`../task.md`](../task.md) §9): keep `Match.Muestra *Card` nilable; default off. Don't generate the muestra in `StartHand` unless a config flag is set.
