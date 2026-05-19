# Implementation Plan: Per-Seat Envido Status Indicator

## Goal
In `room.html`, next to each seat, show their current envido participation status:
- **(nothing)** if they folded envido
- **"called X"** if they have committed chips to the envido pot (X = total committed so far)
- **"…"** if they have not yet acted in the envido betting round

Visible only while envido is actively being contested (open & not yet settled).

## Status Decision Logic (per seat)
| Condition | Display |
|---|---|
| Not occupied, or hand not in envido phase | nothing |
| `envido_folded == true` | nothing |
| Player has acted (called/raised/checked) and committed > 0 | `"called X"` |
| Player has acted only as a check with 0 committed | `"called 0"` (still shows participation) |
| Player has not acted yet this envido round | `"…"` |

"Acted" = the player has been the actor at least once during the current `EnvidoBetting` round (covers both Check with 0 committed and Call/Raise with N committed). The BB always has the envido blind pre-paid, so they always have `committed >= envido_blind`; we still want to show "…" for BB until they actually act.

---

## Changes

### 1. Server: track per-player envido state — `internal/game/player.go:9`
Add two fields to `PlayerState`:
```go
EnvidoCommitted int  // total chips put into the envido pot this hand (incl. envido blind)
EnvidoActed     bool // has taken any envido action (check/call/raise) this hand
```
`EnvidoFolded` already exists.

### 2. Server: maintain new fields — `internal/game/match.go` & `envido_bet.go`

- **`StartHand()`** (`match.go:289-301`): reset both new fields to `0` / `false` per player.
- **`postBlind()`** (`match.go:382-394`): when `isEnvido == true`, also `p.EnvidoCommitted += actual` (BB's envido blind contribution).
- **`EnvidoBettingState.Apply()`** (`envido_bet.go:43-119`):
  - On `Fold`: set `p.EnvidoActed = true` (so we don't display "…" for them in the brief window before they're filtered out — but since folded shows nothing, this is moot; still set for consistency).
  - On `Check`: set `p.EnvidoActed = true`.
  - On `Call`: set `p.EnvidoActed = true`, `p.EnvidoCommitted += actual`.
  - On `Raise`: set `p.EnvidoActed = true`, `p.EnvidoCommitted += owed`.

`EnvidoCommitted` survives `ResumeFromEnvido` because it's a new field independent of `BetThisRound` (which gets zeroed/restored at envido close).

### 3. Server: expose to client — `internal/protocol/outbound.go:50-64`
Add to `SeatView`:
```go
EnvidoFolded    bool `json:"envido_folded,omitempty"`
EnvidoCommitted int  `json:"envido_committed,omitempty"`
EnvidoActed     bool `json:"envido_acted,omitempty"`
```

### 4. Server: populate — `internal/protocol/projection.go:49-61`
In the `SeatView{}` literal, add:
```go
EnvidoFolded:    p.EnvidoFolded,
EnvidoCommitted: p.EnvidoCommitted,
EnvidoActed:     p.EnvidoActed,
```

Also expose whether envido is currently being contested. The existing `snapshot.state === 'EnvidoBetting'` is sufficient to gate visibility — no new top-level field needed.

### 5. Client UI — `web/templates/room.html`
Insert a new block inside the per-seat metadata section, after the chips badge (around line 186, before the timer template at line 189), so it sits inside the seat tag underneath the chip count:

```html
<!-- Envido status: visible only during EnvidoBetting -->
<template x-if="$store.game.snapshot?.state === 'EnvidoBetting' && !seat.envido_folded">
    <span class="text-[10px] font-black font-mono uppercase tracking-wider text-pink-400 mt-0.5"
          x-text="seat.envido_acted ? ('called ' + (seat.envido_committed || 0)) : '…'"></span>
</template>
```

Notes:
- Folded players render no envido text (the existing `seat.folded ? 'opacity-30 grayscale'` styling already greys out fully-folded players; envido-folded players are not visually marked yet — out of scope here, they just show no envido indicator).
- Once envido settles, the state transitions back to `TrucoBetting`/`Playing` and the indicator disappears, replaced naturally by the existing `EvAnnounced` toasts ("24 puntos", "Son buenas", etc.) and the eventual `EnvidoReveal` of the winner's hand at settle.

### 6. Tests
- **`internal/game/envido_bet_test.go`** (or wherever envido behavior is tested): assert `EnvidoCommitted` and `EnvidoActed` after Check/Call/Raise/Fold and that BB starts with `EnvidoCommitted == EnvidoBlind` after `StartHand`.
- **`internal/protocol/projection_test.go`** (if it exists): assert the three new `SeatView` fields are projected.

### 7. Out of scope (potential follow-ups)
- Visually distinguish envido-folded players in the seat tag (e.g. small "F" badge or muted color), separate from full-truco folded.
- Persistent display of final envido contributions after settle (currently only shown via the existing toasts and reveal).

---

## Files Touched
1. `internal/game/player.go` — add two fields.
2. `internal/game/match.go` — reset in `StartHand`, increment in `postBlind` envido branch.
3. `internal/game/envido_bet.go` — set `EnvidoActed` + accumulate `EnvidoCommitted` in Apply.
4. `internal/protocol/outbound.go` — extend `SeatView`.
5. `internal/protocol/projection.go` — populate new fields.
6. `web/templates/room.html` — add status `<template>` near line 186.
7. Tests in `internal/game/` and possibly `internal/protocol/`.