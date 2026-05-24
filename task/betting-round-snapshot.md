# Replace `preEnvido*` Fields with `BettingRoundSnapshot`

When envido opens, `match.go` saves six fields so `ResumeFromEnvido` can restore the truco betting context:

```go
preEnvidoStateID   StateID
preEnvidoStage     Stage
preEnvidoActorSeat uint8
preEnvidoCurrentBet int
preEnvidoLastRaiser uint8
preEnvidoBets       []int
```

This is a manual continuation encoded as ad-hoc fields. Phase 9's UY variant will add more nested betting orbits, making the pattern untenable. Bundle the six fields into one struct.

---

## Changes

### 1. Define `BettingRoundSnapshot` in `internal/game/match.go` (or a new `internal/game/snapshot.go`)

```go
type BettingRoundSnapshot struct {
    StateID    StateID
    Stage      Stage
    ActorSeat  uint8
    CurrentBet int
    LastRaiser uint8
    BetsBySeat []int // indexed by Players slice; BetThisRound per seat
}
```

### 2. Replace the six fields on `Match` with one

```go
// before (remove these):
preEnvidoStateID   StateID
preEnvidoStage     Stage
preEnvidoActorSeat uint8
preEnvidoCurrentBet int
preEnvidoLastRaiser uint8
preEnvidoBets       []int

// after (add this):
preEnvidoSnapshot BettingRoundSnapshot
```

### 3. Update `openEnvido` (match.go ~line 710)

Replace the six individual assignments with:

```go
m.preEnvidoSnapshot = BettingRoundSnapshot{
    StateID:    m.CState.StateID(),
    Stage:      m.Stage,
    ActorSeat:  m.ActorSeat,
    CurrentBet: m.CurrentBet,
    LastRaiser: m.LastRaiserSeat,
    BetsBySeat: func() []int {
        bets := make([]int, len(m.Players))
        for i, pl := range m.Players {
            if pl != nil {
                bets[i] = pl.BetThisRound
            }
        }
        return bets
    }(),
}
```

### 4. Update `ResumeFromEnvido` (envido_bet.go ~line 191)

Replace the six individual restores with reads from `m.preEnvidoSnapshot`:

```go
snap := m.preEnvidoSnapshot
m.CurrentBet = snap.CurrentBet
m.LastRaiserSeat = snap.LastRaiser
for i, pl := range m.Players {
    if pl != nil && i < len(snap.BetsBySeat) {
        pl.BetThisRound = snap.BetsBySeat[i]
    }
}
m.Stage = snap.Stage
// ... use snap.StateID and snap.ActorSeat for the switch below
```

### 5. Update `StartHand` reset

Replace individual zero-assignments for the six fields with:

```go
m.preEnvidoSnapshot = BettingRoundSnapshot{}
```

---

## Expected outcome

- Six `preEnvido*` fields on `Match` replaced by one `preEnvidoSnapshot BettingRoundSnapshot`.
- `BettingRoundSnapshot` is a named, documented type ready for Phase 9 stack usage.
- `go test ./...` is green.
