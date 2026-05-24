# Collapse the Four Close Conditions in `TrucoBettingState`

`internal/game/truco_bet.go:124-157` has four labelled conditions (A, B, C, D) for closing the truco betting round:

- **A** — pre-flop, no voluntary raise: close when the frozen BB seat acts last
- **B** — voluntary raise: close when the orbit returns to the raiser
- **C** — safety net: BB is folded/spectator, so A can never fire; close when all chip-holding players have matched
- **D** — raiser went all-in and can never be actor again; close when all chip-holding players have matched

These are four bug-fixes layered on top of each other. The underlying invariant is:

> The round closes when every chip-holding active player has matched `CurrentBet`, AND the action has circled back to whoever last raised (or to BB if no raise).

This can be encoded in a single `bettingRoundClosed(m *Match, actorSeat uint8) bool` predicate, replacing the four branching blocks at the end of `Apply`.

---

## Changes

### 1. Add `bettingRoundClosed` in `truco_bet.go`

```go
// bettingRoundClosed reports whether the current betting orbit is complete.
// It fires when all chip-holding active players have matched CurrentBet AND
// the actor returning control to the raiser (or BB on a no-raise pre-flop).
func bettingRoundClosed(m *Match, actorSeat uint8) bool {
    if !allActiveBetsMatched(m) {
        return false
    }
    // No raise yet: in pre-flop, BB closes the round.
    if m.LastRaiserSeat == 255 {
        return m.Stage == PreFlop && actorSeat == m.handBBSeat
    }
    // Raise in progress: round closes when orbit returns to raiser,
    // OR raiser is all-in (can never be actor) and all others matched.
    raiserBroke := m.Players[m.LastRaiserSeat] != nil && m.Players[m.LastRaiserSeat].Chips == 0
    return m.nextBettingActiveSeatAfter(actorSeat) == m.LastRaiserSeat || raiserBroke
}
```

### 2. Replace conditions A–D in `Apply`

After marking the actor as having acted and advancing `m.ActorSeat`, replace the four `if` blocks (lines ~124–157) with:

```go
if bettingRoundClosed(m, a.Seat) {
    evs = append(evs, m.closeTrucoBetting()...)
    return evs, nil
}
```

### 3. Run integration tests

The integration test suite (`internal/game/integration_test.go`) covers the edge cases (BB-last, voluntary raise, folded BB, all-in raiser). All must pass. If any fail, the predicate has missed an edge case — fix the predicate, not the tests.

---

## Expected outcome

- Conditions A, B, C, D are gone; one `bettingRoundClosed` call replaces them.
- ~30 LOC removed from `truco_bet.go`.
- `go test ./...` is green.
