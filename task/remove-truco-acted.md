# Remove `PlayerState.TrucoActed` — Derive in Projection

`TrucoActed` (`internal/game/player.go:20`) is set after every truco action and reset between rounds. The FSM close conditions never read it — they use `BetThisRound`, `LastRaiserSeat`, and `handBBSeat` instead. Only the projection reads `TrucoActed` (`internal/protocol/projection.go:60`) to drive a UI badge.

The same information is derivable from `p.BetThisRound >= m.CurrentBet && m.CurrentBet > 0`, which is already available in the projection. `TrucoActed` is redundant domain state.

---

## Changes

### 1. `internal/game/player.go`

Delete the `TrucoActed bool` field from `PlayerState`.

### 2. `internal/game/match.go` and `internal/game/truco_bet.go`

Remove every `p.TrucoActed = true` / `p.TrucoActed = false` assignment. Search for `TrucoActed` and delete all write sites.

### 3. `internal/game/match.go` — `StartHand` reset

Remove `p.TrucoActed = false` from the per-hand reset loop in `StartHand`.

### 4. `internal/protocol/projection.go`

Replace the `TrucoActed` read with the derived expression:

```go
// was: acted = p.TrucoActed
acted := p.BetThisRound >= m.CurrentBet && m.CurrentBet > 0
```

Adjust the projected field (badge / "called $X" label) to use this boolean.

---

## Expected outcome

- `PlayerState` is smaller by one field.
- Mutation sites in `truco_bet.go` and `match.go` are reduced.
- Client behaviour is identical.
- `go test ./...` is green.
