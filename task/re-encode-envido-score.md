# Re-encode `EnvidoScore` as a Struct

`EnvidoScore` is a `uint8` with six overloaded ranges (`internal/game/event.go:45-76`):

| Range   | Meaning            | Actually emitted? |
|---------|--------------------|-------------------|
| 0–33    | declared score     | Yes               |
| 100–133 | "son buenas"       | No (dead code)    |
| 199     | flor (no detail)   | No (dead code)    |
| 200–254 | flor with points   | Yes               |
| 255     | undeclared         | Yes (zero value)  |

The `IsSonBuenas` and `EnvidoFlor=199` branches are dead — the server auto-announces and never emits those values. The client (`web/static/store.js:84-109` `_interpretEnvidoScore`) knows the full encoding. This is complexity with no payoff, and the Phase 9 UY variant will add pieza-envido scores that stress the encoding further.

---

## Changes

### 1. `internal/game/event.go` — replace `EnvidoScore uint8` with a struct

```go
type EnvidoKind uint8

const (
    EnvidoKindUndeclared EnvidoKind = iota
    EnvidoKindPoints                // 0–33
    EnvidoKindFlor                  // flor (pieza-based)
)

type EnvidoScore struct {
    Kind   EnvidoKind `json:"kind"`
    Points int        `json:"points,omitempty"` // 0–33 for Points/Flor
}

var EnvidoUndeclared = EnvidoScore{Kind: EnvidoKindUndeclared}
```

Delete:
- The old `EnvidoScore uint8` type alias
- `EnvidoFlor`, `EnvidoUndeclared` uint8 constants
- `IsDeclared()`, `IsFlor()`, `IsSonBuenas()`, `Points()` methods

### 2. `internal/game/envido_bet.go` — `closeEnvidoBetting` produces the new type

Replace:
```go
score = EnvidoScore(pts)       // old
score = EnvidoScore(200 + pts) // old flor
```
With:
```go
score = EnvidoScore{Kind: EnvidoKindPoints, Points: pts}
score = EnvidoScore{Kind: EnvidoKindFlor, Points: pts}
```

### 3. `internal/game/match.go`

Update `envidoWinnerScore EnvidoScore` (the field type stays the same, just the struct changes). Update `resetEnvidoScores()` to initialise the slice with `EnvidoUndeclared` values.

### 4. `internal/protocol/projection.go`

Update the envido score projection to pass the struct through directly (it will JSON-marshal as `{"kind":"points","points":23}` or `{"kind":"flor","points":28}`).

### 5. `web/static/store.js` — simplify `_interpretEnvidoScore`

Replace the range-arithmetic parser (`if score >= 200...`, `if score >= 100...`) with a switch on `score.kind`:

```js
_interpretEnvidoScore(score) {
    if (!score) return null
    switch (score.kind) {
        case 'points': return { label: String(score.points), isFlor: false }
        case 'flor':   return { label: `Flor (${score.points})`, isFlor: true }
        default:       return null
    }
}
```

---

## Expected outcome

- `EnvidoScore` is a self-describing struct; no range arithmetic anywhere.
- Dead encoding ranges (son buenas, flor=199) are deleted.
- Wire format changes: clients receive `{"kind":"points","points":23}` instead of `23`. Update any integration tests that assert raw score values.
- `go test ./...` is green.
