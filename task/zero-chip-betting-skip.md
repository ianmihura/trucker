# Implementation Plan: Skip 0-Chip Players in Betting Rounds

## Problem

A player who spends all their chips on the envido pot is left with `Chips == 0`. When the game
returns to truco betting, that player is treated as a normal actor — they're offered Check/Call
actions they cannot fulfill and their turn blocks the hand from progressing.

Two sub-cases:
- **0 chips + 0 BetThisRound (truco)**: player has no stake in the main pot → effectively folded.
- **0 chips + BetThisRound > 0 (truco)**: player is all-in for what they already committed → they
  stay in the hand and can play cards, but cannot perform any betting action.

---

## Invariant to enforce

> A player with `Chips == 0` is never set as `m.ActorSeat` while in a betting state
> (TrucoBetting or EnvidoBetting). `ValidActions` for such players returns nil as a safety net.

---

## Changes

### 1. `internal/game/match.go` — two new helpers

Add alongside `nextActiveSeatAfter` and `nextEnvidoActiveSeatAfter`:

```go
// nextBettingActiveSeatAfter skips folded AND 0-chip players.
// Use when advancing the actor inside TrucoBetting.
func (m *Match) nextBettingActiveSeatAfter(from uint8) uint8 {
    n := uint8(len(m.Players))
    for i := uint8(1); i <= n; i++ {
        s := (from + i) % n
        p := m.Players[s]
        if p != nil && !p.Folded && p.Chips > 0 {
            return s
        }
    }
    return 255
}

// nextEnvidoBettingActiveSeatAfter skips folded, envido-folded, AND 0-chip players.
// Use when advancing the actor inside EnvidoBetting.
func (m *Match) nextEnvidoBettingActiveSeatAfter(from uint8) uint8 {
    n := uint8(len(m.Players))
    for i := uint8(1); i <= n; i++ {
        s := (from + i) % n
        p := m.Players[s]
        if p != nil && !p.Folded && !p.EnvidoFolded && p.Chips > 0 {
            return s
        }
    }
    return 255
}
```

### 2. `internal/game/match.go` — fix `allActiveBetsMatched`

0-chip players are already all-in and cannot match a higher bet. Exclude them from the
"everyone must match" requirement:

```go
func allActiveBetsMatched(m *Match) bool {
    for _, p := range m.Players {
        if p != nil && !p.Folded && p.Chips > 0 && p.BetThisRound != m.CurrentBet {
            return false
        }
    }
    return true
}
```

### 3. `internal/game/match.go` — `ResumeFromEnvido` (line ~168)

After the BetThisRound restoration loop, add two steps before setting `m.ActorSeat`:

**Step A — auto-fold 0-chip 0-bet players**: a player who spent all chips on envido and never
bet anything on truco has no stake and cannot continue the truco hand.

```go
for i, pl := range m.Players {
    if pl != nil && !pl.Folded && pl.Chips == 0 && pl.BetThisRound == 0 {
        pl.Folded = true
        // emit EvFolded (EnvidoCtx: false — this is a truco fold)
    }
}
// If only 1 active player remains, settle immediately and return.
```

**Step B — use betting-aware helper for initial actor**:

Replace:
```go
m.ActorSeat = m.preEnvidoActorSeat
if m.Players[m.ActorSeat] == nil || m.Players[m.ActorSeat].Folded {
    m.ActorSeat = m.nextActiveSeatAfter(m.ActorSeat)
}
```
With:
```go
m.ActorSeat = m.preEnvidoActorSeat
if m.Players[m.ActorSeat] == nil || m.Players[m.ActorSeat].Folded || m.Players[m.ActorSeat].Chips == 0 {
    m.ActorSeat = m.nextBettingActiveSeatAfter(m.ActorSeat)
}
```

### 4. `internal/game/match.go` — `openEnvido` (line ~678)

Replace `nextActiveSeatAfter` with `nextEnvidoBettingActiveSeatAfter` when setting the first
envido actor:

```go
// was:
m.ActorSeat = m.nextActiveSeatAfter(a.Seat)
// becomes:
m.ActorSeat = m.nextEnvidoBettingActiveSeatAfter(a.Seat)
```

### 5. `internal/game/truco_bet.go` — `ValidActions`

Add a 0-chip guard immediately after the folded check (line ~16):

```go
if p.Chips == 0 {
    return nil
}
```

### 6. `internal/game/truco_bet.go` — `Apply`, actor advancement (line ~115)

Replace:
```go
m.ActorSeat = m.nextActiveSeatAfter(a.Seat)
```
With:
```go
m.ActorSeat = m.nextBettingActiveSeatAfter(a.Seat)
```

### 7. `internal/game/playing.go` — `applyRaiseTruco` (line ~92)

When opening a new TrucoBetting phase from card play, use the betting-aware helper so the first
actor is never a 0-chip player:

```go
// was:
m.ActorSeat = m.nextActiveSeatAfter(a.Seat)
// becomes:
m.ActorSeat = m.nextBettingActiveSeatAfter(a.Seat)
```

### 8. `internal/game/envido_bet.go` — `ValidActions`

Add a 0-chip guard after the folded/envido-folded check (line ~27):

```go
if p.Chips == 0 {
    return nil
}
```

### 9. `internal/game/envido_bet.go` — `Apply`, actor advancement (line ~111)

Replace:
```go
m.ActorSeat = m.nextEnvidoActiveSeatAfter(a.Seat)
```
With:
```go
m.ActorSeat = m.nextEnvidoBettingActiveSeatAfter(a.Seat)
```

---

## Edge cases

| Case | Handling |
|---|---|
| 0-chip player is the very first actor when a betting phase opens | Handled by changes 3B, 4, and 7 — the initial `ActorSeat` now uses betting-aware helpers |
| 0-chip player has BetThisRound > 0 (all-in for truco) | Skipped in betting turn; stays in hand; plays cards normally in PlayingState |
| 0-chip player has BetThisRound == 0 (zero stake) | Auto-folded in `ResumeFromEnvido` (change 3A) |
| All remaining players have 0 chips after auto-fold | `activeSeatCount() == 1` → `settle()` |
| `allActiveBetsMatched` with a 0-chip all-in player | Change 2 excludes 0-chip players from the match requirement |
| EnvidoBetting close: orbit returns to `LastRaiserSeat` skipping 0-chip players | Works naturally — raiser always had chips at raise time; 0-chip players are skipped in orbit |

---

## Tests (`internal/game/integration_test.go`)

Add at the end, prefixed `ZC-` (zero-chip):

- **ZC-01**: After envido drains player A to 0 chips (BetThisRound > 0), TrucoBetting closes without
  requiring player A to act — betting round advances past them.
- **ZC-02**: After envido drains player A to 0 chips with 0 truco bet, `ResumeFromEnvido` auto-folds
  them; only 1 active player remains → hand settles immediately.
- **ZC-03**: `TrucoBettingState.ValidActions` returns nil for a player with 0 chips.
- **ZC-04**: `EnvidoBettingState.ValidActions` returns nil for a player with 0 chips.

---

## Files touched

1. `internal/game/match.go` — new helpers, `allActiveBetsMatched`, `ResumeFromEnvido`, `openEnvido`
2. `internal/game/truco_bet.go` — `ValidActions`, `Apply`
3. `internal/game/playing.go` — `applyRaiseTruco`
4. `internal/game/envido_bet.go` — `ValidActions`, `Apply`
5. `internal/game/integration_test.go` — ZC-01 through ZC-04
