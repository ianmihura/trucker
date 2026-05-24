# Add `StateWaiting` to Absorb the `Sit` Special Case

`internal/game/match.go:225-227` special-cases the `Sit` action before the FSM dispatch:

```go
if a.Kind == Sit {
    return m.ApplySit(a)
}
```

`Sit` bypasses the current `CState` entirely. The result is "Match has 4 states + Sit" — Sit is a hidden fifth code path. This also produces scattered `if m.ActorSeat == 255` guards throughout the codebase that signal "game hasn't started yet."

A `StateWaiting` (entered when seated count < 2, before any hand begins) absorbs `Sit` naturally and removes the special case.

---

## Changes

### 1. `internal/game/stage.go` — add `StateWaiting`

```go
const (
    StatePlaying StateID = iota
    StateTrucoBetting
    StateEnvidoBetting
    StateEnvidoReveal  // if that task has landed
    StateWaiting       // new: < 2 players seated
    StateEnd
)
```

Update `String()`.

### 2. Create `internal/game/waiting.go`

```go
package game

type WaitingState struct{ match *Match }

func (s *WaitingState) StateID() StateID { return StateWaiting }

func (s *WaitingState) ValidActions(m *Match, seat int) []ActionKind {
    p := m.Players[seat]
    if p == nil {
        return []ActionKind{Sit}
    }
    return nil // already seated; nothing to do until hand starts
}

func (s *WaitingState) Apply(m *Match, a Action) ([]Event, error) {
    if a.Kind != Sit {
        return nil, fmt.Errorf("only Sit is valid while waiting for players")
    }
    return m.applySit(a) // rename ApplySit → applySit (unexported)
}
```

### 3. `internal/game/match.go` — remove the `Sit` special case from `Apply`

Delete:
```go
if a.Kind == Sit {
    return m.ApplySit(a)
}
```

`Apply` now routes all actions through `m.CState.Apply(m, a)` uniformly.

### 4. `NewMatch` — initialise with `WaitingState`

When a match is created with fewer than 2 players:

```go
m.CState = &WaitingState{match: m}
m.StateID = StateWaiting
```

When `WaitingState.Apply` receives a `Sit` that brings seated count to ≥ 2, transition:

```go
evs = append(evs, m.StartHand()...)
```

(This is the same logic currently at `match.go:267-269`.)

### 5. Remove `ActorSeat == 255` guards

Search for `m.ActorSeat == 255` and `r.Match.ActorSeat == 255` checks that exist solely to detect "game hasn't started." Replace with `m.StateID == StateWaiting` where appropriate, or eliminate (since `WaitingState.ValidActions` already returns nil for non-Sit actions).

---

## Expected outcome

- `Sit` is no longer a special case in `Apply`; it flows through the FSM like any other action.
- `if m.ActorSeat == 255` guards related to pre-game state are replaced or removed.
- `ApplySit` becomes an unexported helper called only from `WaitingState`.
- `go test ./...` is green.
