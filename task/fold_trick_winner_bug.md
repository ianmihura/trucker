# Bug: Folded Player Cards Counted in Trick Resolution

## Summary

When a player folds mid-hand their cards played in **previous tricks** still
influence the `trick.Winner` stored by `resolveTrick`, and their card in the
**current trick** (trick 2 when they fold instead of playing) is still present
in `trick.Cards` at zero value — but the fold-aware zero-out only happens
inside `HandWinner`, which is called much later at `settle()`. The early-win
shortcut in `resolveTrick/Hand2` and the `trick.Winner` field bypass that
fold-aware path entirely.

---

## Root Cause

### `resolveTrick` (`playing.go:181`)

```go
winner, parda := rules.TrickWinner(trick.Cards) // <── no fold zeroing here
trick.Winner = winner                            // stores fold-unaware result
```

`TrickWinner` receives the raw `trick.Cards` slice — **folded players' cards
are not zeroed before this call**. The stored `trick.Winner` therefore
reflects the result *as if no one had folded*, and this value is later
compared for the early-win shortcut.

### Early-win shortcut in Hand2 (`playing.go:202-209`)

```go
t0Winner := m.Tricks[0].Winner   // set by previous resolveTrick (fold-unaware)
if (trick.Winner != rules.Parda && trick.Winner == t0Winner) || ...
```

Both `t0Winner` and `trick.Winner` (trick 2) come from fold-unaware
`TrickWinner` calls. If seat A won trick 1 and then folded during trick 2,
`t0Winner == A` (fold-unaware), but the settle / pot should ignore A.
The shortcut fires incorrectly or silently produces the wrong winner seat.

### Concrete examples from the bug report

**Example 1 (2-player version for clarity)**
```
Trick 1: A wins (1e)
Trick 2: A folds (no card played), B plays 2c, C plays 10c
         → B wins trick 2 automatically (only non-folded players)
```
Current code: `TrickWinner(trick.Cards)` for trick 2 sees seat A's card as
`zero` (never played a card in trick 2) and correctly returns B as winner of
trick 2, but `t0Winner == A` (fold-unaware). The early-win check at line 205
compares `trick.Winner(B) == t0Winner(A)` → false, so it doesn't early-settle
even though B should win immediately.

More critically: when `HandWinner` is eventually called at settle, it receives
`Tricks[0].Winner == A` (from the fold-unaware record), but A is folded.
`HandWinner` zeros folded cards and recomputes trick 0's effective winner
correctly, *but* the `resolveTrick` early-win path can settle before
`HandWinner` ever runs, using the stale fold-unaware `trick.Winner` values.

**Example 2**
```
Trick 1: A 1e wins, B 7e, C 4c
Trick 2: A fold, B 5c, C 10c → B should win immediately
         (B won trick 2 and trick 1 effectively belongs to B after A folded)
```
Because `Tricks[0].Winner == A (fold-unaware)` ≠ `trick.Winner == B`, the
early-win check is skipped and a pointless trick 3 is played.

**Example 3**
```
Trick 1: A 1e wins, B 7e, C 4c
Trick 2: A fold, B 2c, C 10c → B wins trick 2
Trick 3: B 1c, C 4b → B wins
```
Same cause: the unnecessary trick 3 is played because the early-win check
in Hand2 compares fold-unaware winners.

---

## Affected Code

| File | Location | Issue |
|---|---|---|
| `internal/game/playing.go` | `resolveTrick` L185 | `TrickWinner` called without fold-zeroing |
| `internal/game/playing.go` | `resolveTrick/Hand2` L203 | `t0Winner` comes from fold-unaware stored `trick.Winner` |
| `internal/game/rules/trick.go` | `HandWinner` L45 | Correctly fold-aware, but only called at settle, too late for early-win path |

---

## Fix

### Step 1 — Zero folded seats before calling `TrickWinner` in `resolveTrick`

In `resolveTrick`, build a fold-zeroed copy of `trick.Cards` before resolving,
and store the fold-aware winner in `trick.Winner`:

```go
func (m *Match) resolveTrick(tIdx int) []Event {
    trick := &m.Tricks[tIdx]

    // Zero folded seats so their cards don't influence trick winner.
    plays := make([]Card, len(trick.Cards))
    copy(plays, trick.Cards)
    for i, p := range m.Players {
        if p != nil && p.Folded && i < len(plays) {
            plays[i] = Card{}
        }
    }

    winner, parda := rules.TrickWinner(plays)
    if parda {
        trick.Winner = rules.Parda
    } else {
        trick.Winner = winner
    }
    // ... rest unchanged
}
```

This makes `trick.Winner` fold-aware from the moment it is stored. All
downstream comparisons (early-win shortcut, `HandWinner`) now use a consistent,
correct value.

### Step 2 — Tests to add in `trick_test.go` / `integration_test.go`

**Unit test in `rules/trick_test.go`** — already exists:
`TestHandWinner_FoldedPlayerTrickReverts` covers `HandWinner` fold zeroing.
The existing test passes because `HandWinner` itself is correct.

**New integration scenario** — add to `integration_test.go`:

```
Scenario: player folds after winning trick 1; trick 2 early-win must fire
  - 3 players A, B, C (seats 0, 1, 2)
  - Trick 1: A plays best card (wins), B and C play weaker cards
  - Trick 2: A folds; B plays, C plays, B wins trick 2
  - Expected: hand settles immediately after trick 2 with B as winner
              (not proceeding to trick 3)
```

```
Scenario: fold immediately gives remaining player(s) the pot
  - 2 players A, B
  - Trick 1: A wins
  - Trick 2: A folds
  - Expected: B wins (sole remaining non-folded player)
```

---

## Non-goals

- No change to `HandWinner` in `rules/trick.go` — it is already correct.
- No change to `applyFold` — fold-at-settle (last player standing) is separate
  and correct.
- No change to envido logic.
