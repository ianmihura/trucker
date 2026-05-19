# Feature: "Wins $X" Toast at End of Hand

## Goal

When a hand ends, show a floating toast above every player who won chips from the **main (truco) pot** that hand, displaying the exact amount they received. Split pots (triple parda, multi-winner side pots) show one toast per recipient with each player's correct share.

Envido pot winnings are **not** shown — only truco/main pot.

## Background (from research)

### How chips are distributed (`internal/game/match.go`)

`settle()` (lines 494-566) is called at hand end. It emits a sequence of `EvPotAwarded` events, one per recipient per tier/pool. The current emission points are:

| Line | Source pot | Notes |
|------|-----------|-------|
| `match.go:517` | Envido pot (walkover, single survivor) | NOT main pot |
| `match.go:553` | Envido pot fall-through to truco winner(s) when nobody declared envido | **IS** main-pot semantics — undeclared envido pot is awarded to truco hand winner(s) |
| `match.go:630` | Main pot (per side-pot tier, per eligible winner) | **IS** main pot |
| `match.go:736` (`awardEnvidoPot`) | Envido BB refund | NOT main pot |
| `match.go:745` (`awardEnvidoPot`) | Envido pot to highest declarer | NOT main pot |
| `envido_bet.go:65` | Envido pot refund when everyone but one folds envido | NOT main pot |

Split logic for the main pot (lines 622-630): `share := tierPot / len(eligible); remainder := tierPot % len(eligible)`. Remainder goes to first eligible winner. **The implementation already correctly handles split-pot math** — we just need to surface each recipient's exact `Amount` to the client.

For the envido-fall-through case (`match.go:543-557`), split math is the same and the resulting chips are conceptually part of the truco win (the truco winner gets the abandoned envido pot). Treat these awards as main-pot for toast purposes.

### Event wire shape

`game.Event` (`internal/game/event.go:32-43`) already has `EnvidoCtx bool`, which is projected to the wire as `envido` (`internal/protocol/projection.go:134`). This field is currently used to distinguish action events (Folded/Called/Raised) emitted from `EnvidoBettingState` but is **not set on `EvPotAwarded`** events.

`EvPotAwarded` already carries `Seat` (recipient) and `Amount` (chips) on the wire. No new fields are strictly required — we just need a way to discriminate main-pot from envido-pot awards.

### Client state (`web/static/store.js`)

`store.js:84-107` processes events into `this.toasts` keyed by seat index. Toasts have `{ text, expires, envido }`. The display layer (`web/templates/room.html:121-127`) shows one toast per seat with pink styling for envido, dark for regular actions.

The client currently ignores `PotAwarded`, `HandWon`, `Settled`, `GameOver` entirely.

## Design

### Approach: discriminate main-pot awards via `EnvidoCtx`

Set `EnvidoCtx = true` on `EvPotAwarded` events that come from envido pools, and leave it `false` for main-pot awards (including the envido-fall-through-to-truco-winner case at `match.go:553`). The client filters to `kind === 'PotAwarded' && !ev.envido` and renders one toast per such event.

This reuses an existing field rather than introducing a new one, and naturally extends the envido-vs-not semantics already in place.

**Caveat — semantic stretch:** `EnvidoCtx` currently means "this event happened during envido betting". Tagging envido-pot awards with it stretches the meaning to "this event relates to the envido side". Acceptable because (a) all current uses are display-side discriminators, and (b) the alternative is adding a new field used only by one event kind. Document the broadened meaning in a comment on the `Event` struct.

### Why not a new event kind (e.g. `EvHandResult`)?

Considered and rejected:
- Would require aggregating per-recipient totals server-side and replaying the split math the client already has access to.
- Side-pot tier ordering matters for replay correctness; collapsing into one summary event loses information replays may need later.
- More surface area, more tests, no immediate benefit.

Keep `EvPotAwarded` as the granular event; client aggregates by recipient if multiple awards land on the same seat in one settle (e.g. multi-tier all-in where the same winner takes two tiers).

## Implementation

### Step 1 — Tag envido-related `EvPotAwarded` events in `internal/game/`

Add `EnvidoCtx: true` to these emissions:

- `match.go:517` — walkover envido pot to lone survivor.
- `match.go:736` — envido BB refund inside `awardEnvidoPot`.
- `match.go:745` — envido pot to highest declarer inside `awardEnvidoPot`.
- `envido_bet.go:65` — envido refund when all but one fold envido.

**Do NOT** tag:
- `match.go:553` — undeclared envido pool fall-through to truco winners. These chips functionally belong to the truco win and should appear in the "wins $X" toast.
- `match.go:630` — main pot side-pot tier awards.

Update the doc comment on `Event.EnvidoCtx` (`event.go:42`) to read: "true when the event relates to the envido side pot or was emitted from EnvidoBettingState".

### Step 2 — No protocol changes needed

`EnvidoCtx` is already projected via `projection.go:134`. Verify by re-reading; no edit expected.

### Step 3 — Client toast handler in `web/static/store.js`

In `_processToasts(events)` (lines 84-107), add a third branch alongside `Announced` and the action-kind set:

```js
// Inside the loop, before the actionKinds check:
if (ev.kind === 'PotAwarded' && !ev.envido) {
    const amount = ev.amount ?? 0;
    if (amount <= 0) continue;
    if (next === null) next = { ...this.toasts };
    // Aggregate if same seat already has a pending win toast this batch
    // (covers multi-tier side-pot wins where same seat gets two awards).
    const existing = next[ev.seat];
    const total = (existing?.win ? (existing.winAmount + amount) : amount);
    next[ev.seat] = {
        text: `wins $${total}`,
        expires: Date.now() + 4000,
        envido: false,
        win: true,
        winAmount: total,
    };
    continue;
}
```

Notes:
- Toast lifetime 4000ms — longer than action toasts (2500ms) so it lingers visibly until the next hand auto-starts (~4s later per `internal/hub/room.go:160-169`).
- `win: true` and `winAmount` fields let us aggregate multiple `EvPotAwarded` events landing on the same seat in one `STATE_UPDATE` (multi-tier side pots).
- Aggregation only happens within a single event batch. Across snapshots there's no carryover risk because settlement emits all `EvPotAwarded` in one batch.
- We skip `amount <= 0` defensively; settle never emits zero-amount awards today but the guard is cheap.

### Step 4 — Toast styling in `web/templates/room.html`

Current toast div (lines 121-127):
```html
<div x-show="seat.occupied && !!$store.game.toasts[seat.index]"
     ...
     :class="$store.game.toasts[seat.index]?.envido
         ? 'bg-pink-600 border-pink-400/40 text-white'
         : 'bg-slate-900 border-white/10 text-white'"
```

Extend the `:class` ternary to a three-way conditional so win toasts get a celebratory color (green/gold):

```html
:class="$store.game.toasts[seat.index]?.win
    ? 'bg-emerald-600 border-emerald-400/40 text-white'
    : $store.game.toasts[seat.index]?.envido
        ? 'bg-pink-600 border-pink-400/40 text-white'
        : 'bg-slate-900 border-white/10 text-white'"
```

No other markup changes — the existing toast container handles positioning per seat.

## Edge Cases Verified

| Scenario | Behavior |
|----------|----------|
| Single winner, no envido played | One toast: `wins $X` where X = full main pot. |
| Triple parda (3-way split, no remainder) | Three toasts, one per winner, each showing `wins $share`. |
| Triple parda with remainder (pot not divisible by N) | Three toasts. First winner shows `wins $(share+remainder)`, others `wins $share`. Math already correct in `awardMainPot`. |
| All-in side pot, 2 tiers, same player wins both | One toast aggregating both `EvPotAwarded` amounts: `wins $(tier1+tier2)`. |
| All-in side pot, different winners per tier | One toast per winner with their respective tier share. |
| Walkover (all but one fold) — winner takes envido pot too | Main pot toast shows main pot amount only. Envido pot award is tagged `envido=true`, suppressed from win toast. |
| Nobody declared envido — pot falls to truco winner(s) | The fall-through award (`match.go:553`) is NOT tagged envido. It aggregates with the main-pot awards into a single `wins $(main+fallthrough)` toast per winner. ✅ matches user intent (envido pot that becomes part of truco win is shown). |
| Envido declared and awarded to a player who lost truco | No win toast for that player (their award is envido-tagged). The truco winner still gets their own toast. |
| Game over (`EvGameOver`) | Out of scope — user clarified end-of-hand only. The final hand's `wins $X` toast will appear naturally and `EvGameOver` continues to be ignored by the client. |

## Testing

### Backend tests (`internal/game/`)

Add to `internal/game/integration_test.go`:

1. **`TestPotAwardedEnvidoTagging`** — Play a hand with envido declared and main pot awarded. Verify:
   - Main-pot `EvPotAwarded` events have `EnvidoCtx == false`.
   - Envido-pot `EvPotAwarded` has `EnvidoCtx == true`.
2. **`TestPotAwardedSplitMath`** — Triple parda with a pot not divisible by 3 (e.g. 100 chips, 3 winners → shares 34/33/33). Verify `EvPotAwarded` amounts sum to 100 and remainder goes to first winner.
3. **`TestPotAwardedFallthroughNotTaggedEnvido`** — Run a hand where nobody declares envido, BB posted envido blind. Verify the envido-fall-through `EvPotAwarded` at `match.go:553` has `EnvidoCtx == false` (so it shows up in win toast).
4. **`TestPotAwardedWalkoverEnvidoTagged`** — Walkover (all fold but one). Verify the envido walkover award has `EnvidoCtx == true`.

Re-run full suite (`go test ./internal/game/...`) to confirm no regressions — existing assertions on `EvPotAwarded` should be unaffected since `EnvidoCtx` is additive.

### Frontend (manual)

In a browser:
1. Win a heads-up hand cleanly — green toast `wins $X` appears over winner for ~4s.
2. Force a triple parda (3 players, all tied tricks) — three green toasts simultaneously, sum equals pot.
3. Trigger an all-in side pot where two different players take different tiers — each shows their own amount.
4. Declare and win envido but lose truco — no win toast (envido is suppressed); opponent's win toast still appears for truco.
5. Skip envido entirely (everyone checks past it) — winner's toast includes the envido BB refund.

## Files Touched

| File | Change |
|------|--------|
| `internal/game/event.go` | Update `EnvidoCtx` doc comment. |
| `internal/game/match.go` | Add `EnvidoCtx: true` to `EvPotAwarded` emissions at lines 517, 736, 745. |
| `internal/game/envido_bet.go` | Add `EnvidoCtx: true` to `EvPotAwarded` emission at line 65. |
| `internal/game/integration_test.go` | Add 4 new tests listed above. |
| `web/static/store.js` | Add `PotAwarded` branch in `_processToasts` with aggregation. |
| `web/templates/room.html` | Extend toast class ternary to handle `win` style (emerald). |

No protocol changes. No new event kinds. No new wire fields.

## Out of Scope

- End-of-match (`EvGameOver`) celebration toast — clarified out by user.
- Separate envido-pot win toasts — clarified out by user (main pot only).
- Animation of chips flying from pot to player.
- Persistent "last hand summary" panel.
- Localization of "wins $X" — matches existing English-only toasts ("Fold", "Call N", "Envido N").
