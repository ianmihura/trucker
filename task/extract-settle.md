# Extract `internal/game/settle.go` from `match.go`

`match.go` is ~837 LOC. About 250 lines are settlement logic: `settle`, `awardMainPot`, `awardEnvidoPot`, `advanceMatch`, and their helpers. These functions form a self-contained concern (pot distribution and match progression) that has no reason to live next to the constructor, blind posting, and seat helpers.

---

## What to move

Move the following functions out of `match.go` and into a new file `internal/game/settle.go` (same package, no import changes needed):

- `settle() []Event`
- `awardMainPot(winners []uint8) []Event`
- `awardEnvidoPot() []Event`
- `advanceMatch() []Event`
- Any unexported helpers that are only called by the above (e.g. `nonFoldedSeatsFromMatch`, reward-splitting helpers).

Do **not** move: `CheckTimers`, `lowestCardInHand`, seat-cursor helpers (`nextActiveSeatAfter`, `nextBettingActiveSeatAfter`, etc.), or anything called from `StartHand` / `Apply`.

---

## Steps

1. Create `internal/game/settle.go` with `package game`.
2. Move the target functions verbatim — no logic changes.
3. Remove them from `match.go`.
4. Run `go build ./...` to confirm no import or reference errors.
5. Run `go test ./...` — all tests must pass.

---

## Expected outcome

- `match.go` drops from ~837 LOC to ~550–600 LOC (struct, constructor, `Apply`, `StartHand`, blind posting, seat helpers, `transformCard`, `CheckTimers`, auto-action helpers).
- `settle.go` is ~250 LOC, focused solely on hand settlement and pot distribution.
- Zero behaviour change.
