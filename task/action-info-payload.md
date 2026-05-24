# Populate ActionInfo.Payload with Raise Constraints

`protocol.ActionInfo` already has a `Payload json.RawMessage` field (`internal/protocol/outbound.go:46`) that is always `nil`. The room.html frontend computes raise min/max itself (`room.html:262-272`), hardcoding BB-based math. This duplicates rule knowledge in the client and will break for Phase 9's UY rules (different bet sizing per orbit).

---

## Changes

### 1. `internal/protocol/outbound.go` — define payload struct and populate it

Add a `RaisePayload` struct:

```go
type RaisePayload struct {
    Min int `json:"min"`
    Max int `json:"max"`
}
```

In the function that builds `ActionInfo` for a seat, when the action kind is `Raise`, `RaiseTruco`, or `RaiseEnvido`, marshal a `RaisePayload` into `ActionInfo.Payload`:

- **Min**: current bet + 1 BB (same rule already in `ValidActions`)
- **Max**: player's current chips + their existing `BetThisRound` (all-in cap)

Use `json.Marshal` and assign to `Payload`.

### 2. `web/templates/room.html` — read from payload instead of computing

Remove the inline `raiseMin`/`raiseMax`/`maxBet` computations (around lines 262–272).

Replace them with reads from the action payload. The payload arrives in the snapshot under `valid_actions[i].payload`. Parse it once when the actions update:

```js
const raiseAction = view.valid_actions?.find(a => a.kind === 'raise' || a.kind === 'raise_truco' || a.kind === 'raise_envido')
const raiseMin = raiseAction?.payload?.min ?? 0
const raiseMax = raiseAction?.payload?.max ?? 0
```

Remove any `BB` or `currentBet` math that was previously inline.

### 3. `web/static/store.js` — update any references

If `$store.game` exposes `raiseMin`/`raiseMax` computed properties, update them to delegate to the payload values instead of computing from snapshot fields.

---

## Expected outcome

- The frontend never computes bet sizing; it renders what the server sends.
- Phase 9 UY orbit rules only require a change in the Go projection, not in JS.
- `ActionInfo.Payload` is non-nil for Raise actions.
