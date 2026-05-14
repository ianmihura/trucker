**Implementation Plan – Replace live `BlindSeats()` with frozen `handSBSeat`/`handBBSeat` where appropriate**

---

### 1. Analysis

`BlindSeats()` recomputes SB/BB from the live `seatedCount()` every call. As bots join mid-hand, `seatedCount()` changes, which can shift the returned seats under the 3-player vs heads-up branch. The `handSBSeat`/`handBBSeat` fields freeze these seats at `StartHand()` and are stable for the hand's duration.

---

### 2. All call sites of `BlindSeats()`

| # | File | Line | Context | Replace? |
|---|------|------|---------|----------|
| 1 | `match.go` | 326 | `StartHand()` computes blind seats and freezes them | **No** — this is the canonical call |
| 2 | `match.go` | 691 | `awardEnvidoPot()` — refund envido blind to BB when nobody raised | **Yes** → `m.handBBSeat` |
| 3 | `projection.go` | 40 | `buildSnapshot()` — sets `IsSB`/`IsBB` flags in client snapshot | **Yes** → `m.HandSBSeat()`/`m.HandBBSeat()` |
| 4 | `match_test.go` | 292 | Dead call (result discarded) | No — test; irrelevant |
| 5 | `match_test.go` | 298 | Manual blind-posting in test | No — test; simulates StartHand |
| 6 | `integration_test.go` | 99, 105 | `sbSeat()`/`bbSeat()` test helpers | No — tests need live state |
| 7 | `integration_test.go` | 290 | `TestB08_HeadsUpDealerIsSB` | No — test; tests the formula |

Only **#2** and **#3** need replacement in production code.

---

### 3. Changes

#### 3a. Export getters on `Match` (`internal/game/match.go`)

`handSBSeat`/`handBBSeat` are unexported; `protocol` package needs access. Add getters near the field declaration:

```go
func (m *Match) HandSBSeat() uint8 { return m.handSBSeat }
func (m *Match) HandBBSeat() uint8 { return m.handBBSeat }
```

#### 3b. `awardEnvidoPot()` refund (`internal/game/match.go:691`)

Current:
```go
_, bbSeat := m.BlindSeats()
if m.Players[bbSeat] != nil && m.EnvidoPot > 0 {
```

Replace with:
```go
bbSeat := m.handBBSeat
if m.Players[bbSeat] != nil && m.EnvidoPot > 0 {
```

#### 3c. Snapshot blind flags (`internal/protocol/projection.go:40`)

Current:
```go
sbSeat, bbSeat := m.BlindSeats()
```

Replace with:
```go
sbSeat, bbSeat := m.HandSBSeat(), m.HandBBSeat()
```

---

### 4. Files modified

| File | Action |
|------|--------|
| `internal/game/match.go` | Add `HandSBSeat()`/`HandBBSeat()` getters; change line 691 to use `m.handBBSeat` |
| `internal/protocol/projection.go` | Change line 40 to use getters |
