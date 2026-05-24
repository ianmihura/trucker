# Add `StateEnvidoReveal` to Replace the 3-Second Timer Hack

After envido closes, `closeEnvidoBetting()` auto-announces scores and awards the pot, then the room schedules `MsgResumeEnvido` after a 3-second `time.AfterFunc` (`internal/hub/room.go:172-180`) so the UI has time to display toasts. The frontend also uses a `setTimeout(2000)` in `store.js:115` to sequence the display. Two systems with two magic numbers that must stay in sync.

The cleaner model: a real short-lived FSM state (`StateEnvidoReveal`) that the server enters after announcing, waits its deadline, then exits automatically. The deadline is projected to the client like any other state, so the frontend renders directly instead of guessing.

---

## Changes

### 1. `internal/game/stage.go` — add `StateEnvidoReveal`

```go
const (
    StatePlaying StateID = iota
    StateTrucoBetting
    StateEnvidoBetting
    StateEnvidoReveal  // new: paused after auto-announce, before resuming play
    StateEnd
)
```

Update the `String()` method to include `"EnvidoReveal"`.

### 2. Create `internal/game/envido_reveal.go`

```go
package game

import "time"

type EnvidoRevealState struct{ match *Match }

func (s *EnvidoRevealState) StateID() StateID { return StateEnvidoReveal }

func (s *EnvidoRevealState) ValidActions(m *Match, seat int) []ActionKind {
    return nil // no player actions in this state
}

func (s *EnvidoRevealState) Apply(m *Match, a Action) ([]Event, error) {
    return nil, fmt.Errorf("no actions accepted during envido reveal")
}
```

### 3. `internal/game/match.go` — expose `ResumeFromEnvido` as a timed trigger

Add a method `TickEnvidoReveal() ([]Event, bool)` that the room calls on a timer:

```go
func (m *Match) TickEnvidoReveal() ([]Event, bool) {
    if m.StateID != StateEnvidoReveal {
        return nil, false
    }
    if time.Now().Before(m.Deadline) {
        return nil, false
    }
    return m.ResumeFromEnvido(), true
}
```

### 4. `internal/game/envido_bet.go` — `closeEnvidoBetting` transitions to `StateEnvidoReveal`

At the end of `closeEnvidoBetting`, instead of setting `m.EnvidoSettled = true` and relying on the room to schedule a resume:

```go
m.CState = &EnvidoRevealState{match: m}
m.StateID = StateEnvidoReveal
m.Deadline = time.Now().Add(3 * time.Second)
```

Remove the `m.EnvidoSettled = true` assignment (this field is being replaced by `EnvidoPhase()` per the `envido-phase-method` task; if that task hasn't landed yet, keep the flag but also set the state).

### 5. `internal/hub/room.go` — replace `time.AfterFunc` + `MsgResumeEnvido`

Remove the block at lines 172-180 that watches for `EnvidoSettled` and schedules `MsgResumeEnvido`. Replace with a periodic tick (or a single `time.AfterFunc` keyed to the projected deadline) that calls `r.Match.TickEnvidoReveal()` and broadcasts the resulting events.

The simplest approach: `time.AfterFunc(3*time.Second + 100*time.Millisecond, func() { r.Inbox <- InboundMessage{Kind: MsgResumeEnvido} })` — same as today but triggered by the state transition rather than the `EnvidoSettled` flag check.

### 6. `internal/protocol/projection.go` — project the deadline

When `m.StateID == StateEnvidoReveal`, project `m.Deadline` onto the snapshot so the frontend knows how long the reveal phase lasts without a magic `setTimeout`.

### 7. `web/static/store.js` — remove hardcoded `setTimeout(2000)`

Replace the `setTimeout` toast sequencing (around line 115) with a render driven by the snapshot's reveal deadline or the `EnvidoReveal` phase change event.

---

## Expected outcome

- `time.AfterFunc(3s)` in room.go is keyed to a real state transition, not a flag check.
- Frontend no longer needs a `setTimeout` to sequence toasts; it reads the projected deadline.
- `EnvidoSettled` bool can be removed once `envido-phase-method` task also lands.
- `go test ./...` is green.
