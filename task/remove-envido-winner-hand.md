# Remove `envidoWinnerHand` from `Match`

`internal/game/match.go:60` stores `envidoWinnerHand []Card` — the envido winner's full original hand — so `settle()` can emit `EvEnvidoReveal`. But the winner's full hand is already reconstructable at emit time:

```go
winner := m.Players[m.envidoWinnerSeat]
fullHand := append(winner.Played, winner.Hand...)
```

`Played` holds cards already played in tricks; `Hand` holds cards still in hand. Together they are the original 3-card hand. Storing a redundant copy on `Match` with a hand-scoped lifetime is unnecessary.

---

## Changes

### 1. `internal/game/match.go` — delete `envidoWinnerHand`

Remove the field:
```go
envidoWinnerHand []Card // delete this
```

Remove the reset in `StartHand`:
```go
m.envidoWinnerHand = nil // delete this
```

### 2. `internal/game/envido_bet.go` — remove all writes to `envidoWinnerHand`

Find every `m.envidoWinnerHand = ...` assignment and delete it. The value was previously captured at pot-award time in `awardEnvidoPot` or `closeEnvidoBetting`.

### 3. `internal/game/match.go` — `settle()` reconstructs the hand inline

In `settle()` (or `awardEnvidoPot`), where `EvEnvidoReveal` is emitted, replace:

```go
// before
Cards: m.envidoWinnerHand,

// after
Cards: m.getPlayerFullHand(m.envidoWinnerSeat),
```

`getPlayerFullHand` already exists on `Match` (it is called in `closeEnvidoBetting` for score computation). It returns `append(p.Played, p.Hand...)`. Reuse it here.

### 4. Confirm `getPlayerFullHand` is correct at settle time

At the point `settle()` emits `EvEnvidoReveal`, the hand may already have all cards in `Played` (if all tricks were completed). Verify that `getPlayerFullHand` returns all 3 cards in both cases (mid-hand settle and end-of-3-tricks settle). Add a test case if coverage is missing.

---

## Expected outcome

- One field removed from `Match`.
- No redundant copy of winner's hand kept across the lifetime of a hand.
- `EvEnvidoReveal` still carries the correct 3 cards.
- `go test ./...` is green.
