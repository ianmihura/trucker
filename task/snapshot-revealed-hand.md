# Move `revealedHands` Lifetime to the Snapshot

`web/static/store.js:179-189` keeps a `revealedHands` map keyed by seat, populated when `EvEnvidoReveal` arrives and cleared when `NewHandStarted` fires. This works because the two events happen to arrive in the right order — but it's client-side bookkeeping of server-side truth.

If event ordering ever changes (e.g. `EvEnvidoReveal` is delayed or batched differently), the client desyncs. The correct owner is the server: project `revealed_hand []Card` per seat in the snapshot, zeroed at the start of each new hand.

---

## Changes

### 1. `internal/protocol/outbound.go` — add `RevealedHand` to the per-seat snapshot

In the `SeatView` (or equivalent per-seat struct), add:

```go
RevealedHand []card.Card `json:"revealed_hand,omitempty"`
```

### 2. `internal/protocol/projection.go` — populate `RevealedHand`

When projecting a seat, if `m.envidoWinnerSeat == uint8(seat)` and `len(m.envidoWinnerHand) > 0`, set `RevealedHand = m.envidoWinnerHand`. Otherwise leave it nil (omitempty drops it from JSON).

`envidoWinnerHand` is already stored on Match for the `EvEnvidoReveal` event in `settle()`. The projection just needs to expose it per-seat.

### 3. `internal/game/match.go` — `StartHand` already resets `envidoWinnerHand`

Confirm that `m.envidoWinnerHand = nil` is in the `StartHand` reset block. If not, add it. This ensures `RevealedHand` is nil in the snapshot for all seats at the start of the next hand — no client-side clearing needed.

### 4. `web/static/store.js` — remove `revealedHands` map

Delete the `revealedHands` object and all its read/write sites. Replace references to `revealedHands[seat]` with `snapshot.seats[seat].revealed_hand` (or however the snapshot field is accessed in the store).

Remove the `NewHandStarted` handler that clears `revealedHands` — the snapshot field is already nil at that point.

### 5. `web/templates/room.html` — update template binding

Update any `x-show` or rendering that reads `revealedHands[seat]` to read from `$store.game.snapshot.seats[seat].revealed_hand` instead.

---

## Expected outcome

- `revealedHands` is gone from `store.js`.
- Reveal lifetime is entirely server-controlled via the snapshot.
- The client renders, not bookkeeps.
- `go test ./...` is green.
