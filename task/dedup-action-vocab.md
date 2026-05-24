# Deduplicate Action Kind Strings Between Bot and Protocol

`internal/bot/bot.go:215-237` declares `actionKindStr` and `parseActionKind` — a local map from `game.ActionKind` to wire string and back. The same mapping already exists in `internal/protocol/outbound.go:103` (`actionKindString`) and `internal/protocol/inbound.go` (parse direction).

The bot is in-process. It has no reason to redeclare the vocabulary. Phase 9 adds new action kinds (`FoldEnvido`, etc.) — today that means updating two places; after this task, one.

---

## Changes

### 1. `internal/protocol/outbound.go` — export `ActionKindString`

Rename `actionKindString` to `ActionKindString` (or add a wrapper) so the bot can import it:

```go
// ActionKindString returns the wire-format string for a given ActionKind.
func ActionKindString(k game.ActionKind) string {
    switch k {
    case game.PlayCard:    return "play_card"
    case game.Check:       return "check"
    case game.Call:        return "call"
    case game.Raise:       return "raise"
    case game.Fold:        return "fold"
    case game.RaiseTruco:  return "raise_truco"
    case game.RaiseEnvido: return "raise_envido"
    case game.Sit:         return "sit"
    default:               return "unknown"
    }
}
```

### 2. `internal/protocol/inbound.go` — export `ParseActionKind`

If a `parseActionKind(string) (game.ActionKind, bool)` function exists (it likely does for decoding inbound JSON), export it:

```go
func ParseActionKind(s string) (game.ActionKind, bool) { ... }
```

### 3. `internal/bot/bot.go` — delete duplicates, import protocol

Delete `actionKindStr` (lines ~215-237) and `parseActionKind` (lines ~271+). Replace their call sites with:

```go
import "trucker/internal/protocol"

// encoding
wire := protocol.ActionKindString(kind)

// decoding
kind, ok := protocol.ParseActionKind(s)
```

### 4. Verify no circular imports

`bot` imports `protocol`; `protocol` imports `game`. `bot` already imports `game`. Adding `bot → protocol` is fine as long as `protocol` does not import `bot` (it doesn't).

---

## Expected outcome

- `actionKindStr` and `parseActionKind` in `bot.go` are deleted.
- One canonical mapping lives in `protocol`; both `inbound.go`, `outbound.go`, and `bot.go` use it.
- Adding a new action kind for Phase 9 requires one line change, not two.
- `go test ./...` is green.
