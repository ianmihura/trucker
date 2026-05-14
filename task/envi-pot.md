
## BUG: Envido pot not awarded to truco winner

**Symptom:** "Sometimes" the envido pot isn't assigned to the bot after it wins the hand.
The "sometimes" comes from two inconsistent code paths in `match.go settle()`.

### Root cause A — walkover: missing `EvPotAwarded` event

File: `internal/game/match.go` lines 469–480 (walkover block in `settle()`).

When the only remaining player wins by walkover (opponent folds truco), the code does:
```go
m.Players[i].Chips += m.EnvidoPot
m.EnvidoPot = 0
```
The chips land in the backend correctly, but **no `EvPotAwarded` event is emitted**.
The subsequent `awardEnvidoPot()` call is a no-op (pot is already 0), so the frontend
never sees an event announcing the envido chip transfer.

**Fix:** emit the event before zeroing the pot:
```go
if m.EnvidoPot > 0 {
    m.Players[i].Chips += m.EnvidoPot
    evs = append(evs, Event{Kind: EvPotAwarded, Seat: uint8(i), Amount: m.EnvidoPot})
    m.EnvidoPot = 0
}
```

### Root cause B — non-walkover: unraised blind refunded to BB, not to winner

File: `internal/game/match.go` `awardEnvidoPot()` lines 663–672.

When nobody raised envido (bots never raise it — see below), all `EnvidoScores`
stay `EnvidoUndeclared`, so `bestSeat == 255` and the pot falls back to a BB refund.
In non-walkover hands the truco winner never gets the envido blind.
This contradicts the walkover path, which explicitly gives the pot to the winner.

**Fix:** in `settle()`, after `awardMainPot(winners)`, before the final `awardEnvidoPot()` call,
award any remaining envido pot to the truco winner(s):
```go
if m.EnvidoPot > 0 && len(winners) > 0 {
    share := m.EnvidoPot / len(winners)
    for _, w := range winners {
        if m.Players[w] != nil {
            m.Players[w].Chips += share
            evs = append(evs, Event{Kind: EvPotAwarded, Seat: w, Amount: share})
        }
    }
    m.EnvidoPot = 0
}
// awardEnvidoPot() is now always a no-op (pot is 0)
evs = append(evs, m.awardEnvidoPot()...)
```
