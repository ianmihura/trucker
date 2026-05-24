# Split `Event` into Domain Events and Transition Signals

The current `Event` struct mixes two conceptually different things:

**Domain events** — describe what happened; replay-worthy:
`EvCardPlayed`, `EvRaised`, `EvCalled`, `EvChecked`, `EvFolded`, `EvEnvidoOpened`, `EvAnnounced`, `EvEnvidoReveal`, `EvTrickWon`, `EvHandWon`, `EvPotAwarded`

**Transition signals** — tell the client to update its view; transient:
`EvTurnAdvanced`, `EvPhaseChanged`, `EvNewHandStarted`, `EvBlindsPosted`, `EvDealt`, `EvPlayerSat`, `EvPlayerEliminated`, `EvSettled`, `EvGameOver`, `EvTurnTimedOut`

The replay layer (`internal/hub/replay.go:37-51`) has a `keepEvent()` filter that discriminates between them. That filter is a symptom: the two kinds differ in kind, not just in a flag.

---

## Changes

### 1. `internal/game/event.go` — define two separate types

```go
// DomainEvent describes something that happened that is replay-relevant.
type DomainEvent struct {
    Kind      EventKind
    Seat      uint8
    Card      *Card
    Amount    int
    Score     EnvidoScore
    Winners   []uint8
    Cards     []Card
    Trick     uint8
    Stage     Stage
    EnvidoCtx bool
}

// Signal is a transient projection cue for connected clients; not persisted.
type Signal struct {
    Kind EventKind // one of: EvTurnAdvanced, EvPhaseChanged, EvNewHandStarted, ...
    Seat uint8
    Stage Stage
}
```

Or, simpler: keep `Event` as is but add an `IsDomain() bool` method that returns the same answer as `keepEvent()` does today, and centralise the definition on `Event` rather than in the replay layer.

**Minimal approach (recommended first step):** add `func (e Event) IsDomain() bool` to `event.go` with the same body as `keepEvent()` in `replay.go`. Then replace `keepEvent(ev.Kind)` in `replay.go` with `ev.IsDomain()`. The split into two types can follow later.

### 2. `internal/hub/replay.go` — remove `keepEvent`

Replace `keepEvent(ev.Kind)` with `ev.IsDomain()`. Delete the `keepEvent` function.

### 3. `internal/game/match.go` — `Apply` returns separate slices (future step)

Once the two-type split is done, `Apply` can return `([]DomainEvent, []Signal, error)`. The room broadcasts both; the replay writer takes only `DomainEvent`. This is the fuller refactor — do it in a follow-up after the minimal step above is stable.

---

## Recommended order

1. Add `Event.IsDomain() bool` and update `replay.go` — 15 minutes, zero risk.
2. In a separate PR: rename/split into `DomainEvent` + `Signal` types — touches every file that constructs or reads an `Event`.
3. In a further PR: change `Apply` signature.

---

## Expected outcome

- `keepEvent()` in `replay.go` is deleted; the filter lives on `Event` itself.
- The distinction between replay-relevant and UI-only events is documented at the type level.
- `go test ./...` is green after each step.
