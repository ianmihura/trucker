# Replace `AskEnvidoOpen` + `EnvidoSettled` with `EnvidoPhase()`

Two boolean fields on `Match` track envido lifecycle:

- `AskEnvidoOpen bool` — true until envido is opened or trick 1 ends
- `EnvidoSettled bool` — true after envido resolves

They are set and cleared at multiple sites and checked independently. Their combined state is an implicit three-way enum that should be explicit.

---

## Changes

### 1. `internal/game/match.go` — add `EnvidoPhase` type and method

```go
type EnvidoPhase uint8

const (
    EnvidoAvailable EnvidoPhase = iota // can still be opened
    EnvidoOpen                         // betting in progress (currently in EnvidoBettingState)
    EnvidoDone                         // resolved this hand
)

func (m *Match) EnvidoPhase() EnvidoPhase {
    switch {
    case m.EnvidoSettled || !m.AskEnvidoOpen:
        if m.EnvidoSettled {
            return EnvidoDone
        }
        return EnvidoAvailable // AskEnvidoOpen was set false by trick-1 end without envido
    default:
        return EnvidoAvailable
    }
}
```

Actually implement it cleanly: replace the two booleans with a single `envidoPhase EnvidoPhase` field (unexported, since all reads go through the method). The values:

- `EnvidoAvailable` — initial state; envido can be opened
- `EnvidoOpen` — set when `openEnvido` is called
- `EnvidoDone` — set when `closeEnvidoBetting` or a single-player envido walkover completes

### 2. Update all write sites

| Old write | Replacement |
|---|---|
| `m.AskEnvidoOpen = true` (StartHand) | `m.envidoPhase = EnvidoAvailable` |
| `m.AskEnvidoOpen = false` (openEnvido) | `m.envidoPhase = EnvidoOpen` |
| `m.AskEnvidoOpen = false` (resolveTrick Hand1) | `m.envidoPhase = EnvidoDone` |
| `m.EnvidoSettled = true` (closeEnvidoBetting) | `m.envidoPhase = EnvidoDone` |
| `m.EnvidoSettled = false` (ResumeFromEnvido) | — (phase stays Done; it was settled) |

### 3. Update all read sites

Replace every `m.AskEnvidoOpen` and `m.EnvidoSettled` check with `m.EnvidoPhase()` comparisons:

- `if m.AskEnvidoOpen` → `if m.EnvidoPhase() == EnvidoAvailable`
- `if m.EnvidoSettled` → `if m.EnvidoPhase() == EnvidoDone`
- `if r.Match.EnvidoSettled && r.Match.StateID == game.StateEnvidoBetting` (room.go:173) → `if r.Match.EnvidoPhase() == game.EnvidoDone && ...`

### 4. Remove the two exported bool fields from `Match`

Delete `AskEnvidoOpen` and `EnvidoSettled` from the struct. Fix any compile errors.

---

## Expected outcome

- Two fields replaced by one unexported field + one method.
- The three-way envido lifecycle is explicit and named.
- All mutation and read sites are updated; `go test ./...` passes.
