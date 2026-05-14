# Phase 9 Implementation Plan — Uruguay Variant

## Variant flag

Both variants share the same codebase. The `withMuestra bool` field already exists on `Match` and is always `false` today. Passing `true` activates UY rules everywhere. All UY-specific branches are gated on `m.withMuestra`. AR tests remain unmodified.

---

## Full pre-flop sequence (UY only)

```
1. Blinds posted (truco BB + envido BB, same as today)
2. Envido pre-flop round   — UTG starts, no check; FoldEnvido stays in truco
3. Truco pre-flop round    — UTG starts, no check; Fold sets TrucoFolded (stays in envido)
4. Muestra revealed        — EvMuestraRevealed emitted
5. Envido post-muestra     — SB starts, check allowed; closes → announce → award envido pot
   (skipped if envido pot has ≤1 player after step 2)
6. Hand1 / card play       — only non-TrucoFolded players act
   (skipped if truco pot had only 1 survivor after step 3)
```

Players who fold envido (step 2) are out of the envido pot for the entire hand but play cards normally.  
Players who fold truco (step 3) set `TrucoFolded = true`: they win/lose no truco chips and play no cards, but they remain in the envido pot and can win it.

---

## Milestone 1 — Rules (pieza-aware flor & envido)

All changes confined to `internal/game/rules/`. Pure functions; no FSM or I/O.

### 1a. `IsPieza(card, muestra Card) bool`
A card is a pieza when `card.UY(muestra).Suit == Pieza`. Extract as a shared helper to avoid repeating the transform.

### 1b. `HasFlor` — extend for UY
Current rule: 3 cards of the same suit.  
Add when `muestra != nil`:
- 1 pieza + 2 cards sharing a suit with each other
- 2 piezas (any two pieza cards, regardless of the third)

The existing 3-same-suit path applies to both variants.

### 1c. `Score` — extend for UY
Current: ignores muestra.  
Add when `muestra != nil` and hand has no flor:
- Hand contains a pieza → `pieza_envido_value + highest_other_envido_value + 20`
- Pieza envido values by rank: 2→10, 4→9, 5→8, 10→7, 11→7
- "Highest other" = max envido value among non-pieza cards (face cards = 0, others = rank)
- Hand has 2+ piezas → flor (not envido, caller error)
- No pieza → existing logic unchanged

Examples from spec: `2p + 7e = 37`, `10p + 2c = 29`, `4p + 10c = 29`.

### 1d. Tests
Table-driven, >90% coverage:
- Each pieza rank, both single-pieza and no-pieza envido
- Flor via 2 piezas; flor via 1 pieza + 2 same-suit
- AR paths unchanged (muestra=nil)

---

## Milestone 2 — New plumbing

### 2a. `action.go`
```go
FoldEnvido  // fold only the envido pot during UY pre-flop; player stays in truco
```

### 2b. `event.go`
```go
EvMuestraRevealed  // after UY truco pre-flop closes; ev.Card carries the muestra
```
`Event.Card *Card` already exists.

### 2c. `state.go` — two new state IDs
```go
StateUYEnvidoPreFlop   // envido orbit before muestra
StateUYTrucoPreFlop    // truco orbit before muestra
```
`StateID.String()` → `"UYEnvidoPreFlop"`, `"UYTrucoPreFlop"`.

### 2d. `PlayerState` — new field
```go
TrucoFolded bool  // folded truco pre-flop in UY; still in envido pot, plays no cards
```
Reset to `false` in `StartHand()`.  
Everywhere card-play code checks `p.Folded`, also check `p.TrucoFolded` (see §5).

### 2e. `Match` — new fields
```go
MuestraRevealed    bool  // false until EvMuestraRevealed fires; gates snapshot projection
trucoPreFlopWinner uint8 // 255 = no pre-flop truco forfeit; set when 1 player survives truco pre-flop
```
Reset both in `StartHand()`.

---

## Milestone 3 — `UYEnvidoPreFlopState`

New file: `internal/game/uy_envido_preflop.go`

### Start condition
Entered from `StartHand()` when `m.withMuestra`. Actor = UTG = `m.nextActiveSeatAfter(bbSeat)`.  
`m.CurrentBet = m.BB`, `m.LastRaiserSeat = 255` (same as AR envido blind orbit).

### Valid actions
| Action | Guard | Effect |
|---|---|---|
| `FoldEnvido` | not already envido-folded | `p.EnvidoFolded = true`; player stays in truco |
| `Call` | owed > 0 | match envido current bet |
| `Raise` | chips > owed | increase envido bet, set `LastRaiserSeat` |

No `Check` — envido is forced pre-flop.  
No `Fold` — folding the hand entirely is done in the truco round.

### Orbit close condition
Mirrors AR truco betting:
- No raise yet: close when BB has acted.
- After a raise: close when orbit returns to `LastRaiserSeat`.

### `closeUYEnvidoPreFlop()`
1. Count envido-active players (`!p.Folded && !p.EnvidoFolded`):
   - **0**: refund all envido blinds to BB; `m.EnvidoSettled = true`.
   - **1**: last player wins envido pot immediately (`EvPotAwarded`); `m.EnvidoSettled = true`.
   - **2+**: do nothing — pot stays open for the post-muestra round.
2. `m.resetBettingRound()`.
3. Set actor = UTG for the truco round.
4. Transition → `UYTrucoPreFlopState`.

---

## Milestone 4 — `UYTrucoPreFlopState`

New file: `internal/game/uy_truco_preflop.go`

### Start condition
Entered from `closeUYEnvidoPreFlop()`. Actor = UTG.  
`m.CurrentBet = m.BB`, `m.LastRaiserSeat = 255`.

### Valid actions
| Action | Guard | Effect |
|---|---|---|
| `Fold` | truco-active count > 1 | `p.TrucoFolded = true`; player stays in envido |
| `Call` | owed > 0 | match truco current bet |
| `Raise` | chips > owed | increase truco bet, set `LastRaiserSeat` |

No `Check` — truco is forced pre-flop.  
`Fold` is hidden when the player is the only truco-active survivor (they cannot fold themselves into oblivion).

### `trucoActiveSeatCount()`
New helper: counts seats where `!p.Folded && !p.TrucoFolded`.

### When a Fold drops truco-active count to 1
Award the truco pot immediately:
```go
m.Players[winner].Chips += m.MainPot
evs = append(evs, Event{Kind: EvPotAwarded, Seat: winner, Amount: m.MainPot})
m.MainPot = 0
m.trucoPreFlopWinner = winner
```
Then fall through to orbit-close (only 1 player left, so orbit is trivially closed).

### Orbit close condition
Same pattern as `UYEnvidoPreFlopState`.

### `closeUYTrucoPreFlop()`
1. `m.resetBettingRound()`.
2. `m.MuestraRevealed = true`; emit `EvMuestraRevealed{Card: m.Muestra}`.
3. Branch on envido pot:
   - **`m.EnvidoSettled`** (0–1 players survived envido pre-flop): skip to step 4.
   - **2+ players**: enter `EnvidoBettingState` (post-muestra round). Set actor = SB, `m.CurrentBet = 0` so Check is valid. Transition `m.StateID = StateEnvidoBetting`. Return; `ResumeFromEnvido` handles the Hand1 transition.
4. If truco was decided pre-flop (`m.trucoPreFlopWinner != 255`) and envido already settled: emit `EvHandWon{Winners: []uint8{m.trucoPreFlopWinner}}` + `EvSettled`; the room schedules the next hand normally.
5. Otherwise (2+ in truco, envido settled): `m.Stage = Hand1`, enter `PlayingState`.

---

## Milestone 5 — Muestra reveal & post-muestra envido round

### Post-muestra envido round
`EnvidoBettingState` is reused with two differences at entry:
- Actor = SB (not last raiser).
- `m.CurrentBet = 0`, all `p.BetThisRound` already reflect what was paid pre-flop → owed = 0 → Check is valid.

Closes via the existing `closeEnvidoBetting()` → `Announced` → 3s delay → `ResumeFromEnvido`.

### `ResumeFromEnvido` — UY extension
After restoring the pre-envido state, check:
```go
if m.withMuestra && m.trucoPreFlopWinner != 255 {
    // truco decided pre-flop; no card play follows
    evs = append(evs, Event{Kind: EvHandWon, Winners: []uint8{m.trucoPreFlopWinner}})
    evs = append(evs, Event{Kind: EvSettled})
    m.Stage = Settled
    return evs
}
```
This covers the path: all-but-one folded truco pre-flop → muestra → envido → hand ends without card play.

---

## Milestone 6 — TrucoFolded propagation

Every place that currently checks `p.Folded` for "should this player act/play?" must also check `p.TrucoFolded`. Affected sites:

| File | Function | Change |
|---|---|---|
| `playing.go` | `ValidActions`, `applyPlayCard`, `applyFold` | `p.Folded \|\| p.TrucoFolded` |
| `playing.go` | `trickComplete` | same |
| `match.go` | `activeSeatCount` | same |
| `match.go` | `nextActiveSeatAfter` | same |
| `match.go` | `postFlopFirstActor` | same |
| `match.go` | `trickLeader` | same |
| `truco_bet.go` | `ValidActions` | same |

`EnvidoBettingState` must NOT check `TrucoFolded` — those players are still in the envido pot.  
`envidoActiveSeatCount` and `nextEnvidoActiveSeatAfter` remain unchanged (only check `Folded || EnvidoFolded`).

---

## Milestone 7 — Match wiring

### `StartHand()`
```go
// Reset UY-specific fields
m.MuestraRevealed = false
m.trucoPreFlopWinner = 255
// Reset PlayerState
for _, p := range m.Players {
    p.TrucoFolded = false
    ...
}

if m.withMuestra {
    m.CState = &UYEnvidoPreFlopState{match: m}
    m.StateID = StateUYEnvidoPreFlop
} else {
    m.CState = &TrucoBettingState{match: m}
    m.StateID = StateTrucoBetting
}
```

### `CheckTimers()` — add UY cases
```go
case StateUYEnvidoPreFlop:
    a.Kind = FoldEnvido  // auto-fold envido on timeout

case StateUYTrucoPreFlop:
    a.Kind = Fold  // auto-fold truco on timeout (sets TrucoFolded)
```

### `transformCard()` — unchanged
Already gates on `m.withMuestra` and uses the muestra card. Correct as-is.

---

## Milestone 8 — Protocol & snapshot

### `outbound.go`
- `actionKindString`: add `FoldEnvido → "fold_envido"`
- `eventKindString`: add `EvMuestraRevealed → "MuestraRevealed"`
- `stateIDString`: add `StateUYEnvidoPreFlop → "UYEnvidoPreFlop"`, `StateUYTrucoPreFlop → "UYTrucoPreFlop"`
- `Snapshot`: add `Muestra *game.Card \`json:"muestra,omitempty"\``

### `projection.go`
- Populate `snap.Muestra` only when `m.MuestraRevealed`
- Copy `ev.Card` to `we.Card` for `EvMuestraRevealed`

### `inbound.go`
- Parse `"fold_envido"` → `game.FoldEnvido`

---

## Milestone 9 — Room creation & server

### `hub/room.go`
```go
func NewRoom(..., variant string) *Room {
    m := game.NewMatch(players, sb, bb, stack, variant == "uy", nil)
    ...
}
```

### `hub/hub.go`
Thread `variant string` through `CreateRoom(name, sb, bb, stack, tempo, capacity, variant)`.

### `server/http.go`
```go
variant := r.FormValue("variant")
if variant != "uy" { variant = "ar" }
room := s.Hub.CreateRoom("Room", sb, bb, stack, tempo, capacity, variant)
```

---

## Milestone 10 — Bot support

### `brain_semi.go`
Add `StateUYEnvidoPreFlop` case:
- `FoldEnvido` if envido score < 15
- `Raise` to `view.BB * 2` if score ≥ 25
- `Call` otherwise

Add `StateUYTrucoPreFlop` case:
- `Fold` (sets TrucoFolded) if hand is very weak (lowest truco card rank < 4)
- `Call` otherwise; `Raise` if strong hand

### `brain_random.go`
Add `FoldEnvido` to the random pool for `StateUYEnvidoPreFlop`.  
Use `Fold` (TrucoFolded semantic) in `StateUYTrucoPreFlop`.

---

## Milestone 11 — Frontend

### Room creation (`lobby.html`)
```html
<select name="variant">
  <option value="ar">Argentino</option>
  <option value="uy">Uruguayo</option>
</select>
```

### Muestra display (`room.html`)
- Show face-down card placeholder in center when `snap.variant === 'uy' && !snap.muestra`
- Show face-up muestra on `EvMuestraRevealed` (store in `$store.game.snapshot.muestra`)
- Toast: `"Muestra: X de Y"` on reveal

### UY envido pre-flop (`snap.state === 'UYEnvidoPreFlop'`)
Normal envido betting panel (Call / Raise slider / Fold Envido). `FoldEnvido` button sends `{kind: "fold_envido"}`. No card-play actions. Label the panel "Envido pre-flop".

### UY truco pre-flop (`snap.state === 'UYTrucoPreFlop'`)
Normal truco betting panel (Call / Raise slider / Fold). Fold here leaves player in envido only. Label the panel "Truco pre-flop".

### `store.js` toasts
- `FoldEnvido` (with `ev.envido = true`) → `"Fold Envido"` (pink)
- `MuestraRevealed` → `"Muestra revelada"`, update `snapshot.muestra`

### `store.js` `snap.variant`
The snapshot already carries `snap.state`. The room creation form value is not needed client-side beyond the state name. If a variant label is wanted in the UI, add `Variant string \`json:"variant"\`` to `Snapshot` in `outbound.go` and populate it from `m.withMuestra`.

---

## Implementation order

```
M1 (rules)
  ↓
M2 (plumbing: action, event, state IDs, PlayerState, Match fields)
  ↓
M3 (UYEnvidoPreFlopState)  →  M4 (UYTrucoPreFlopState)
                                       ↓
                         M5 (post-muestra envido + ResumeFromEnvido)
                                       ↓
                              M6 (TrucoFolded propagation)
                                       ↓
                                  M7 (StartHand wiring)
                                       ↓
               M8 (protocol) + M9 (room/server)  ←— parallel
                                       ↓
               M10 (bots) + M11 (frontend)  ←— parallel
```

M1 is fully independent. M2–M7 are sequential backend work. M8–M11 can run in parallel once M7 is stable.

---

## Key design decisions

1. **Sequential orbits, not simultaneous**: envido pre-flop closes before truco pre-flop starts. Eliminates the need for two concurrent orbit trackers and makes each state a simple, self-contained betting round reusing existing close logic.

2. **`TrucoFolded` is separate from `Folded`**: a player who folds truco pre-flop must still participate in the envido pot. Reusing `Folded = true` would exclude them from `EnvidoBettingState`. `TrucoFolded` propagates to all card-play checks but not to envido-active checks.

3. **`FoldEnvido` is a first-class action kind**: makes the client-side distinction unambiguous (Fold Envido button vs Fold button) without relying on state context.

4. **Truco pot awarded mid-flow when 1 player survives pre-flop**: `m.MainPot` is zeroed immediately. `m.trucoPreFlopWinner` stores the seat. `ResumeFromEnvido` (or `closeUYTrucoPreFlop` when envido was already settled) detects this and emits `EvHandWon` + `EvSettled` without ever entering `PlayingState`.

5. **Post-muestra envido round reuses `EnvidoBettingState` unchanged**: entry conditions (actor = SB, `CurrentBet = 0`) make Check valid. No new state required.

6. **`MuestraRevealed bool`** gates snapshot projection so the muestra card is hidden from clients until the truco pre-flop closes.
