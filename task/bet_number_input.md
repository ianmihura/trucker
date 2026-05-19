# Feature: Editable Bet Size Number Input

## Goal

Allow users to type the bet size directly as a number input beside the slider, in addition to using the slider/preset buttons. This gives precise control over bet amounts without having to drag the slider.

## Current State

In `web/static/templates/room.html` (lines 314-327), the raise sizing controls consist of:
1. Preset buttons: `1 BB`, `½ Pot`, `Pot`, `All-in`
2. A `<input type="range">` slider bound to `raiseAmount`
3. A read-only `<span>` displaying `raiseAmount`

The Alpine.js `x-data` state already exposes:
- `raiseAmount` (current value, two-way bindable)
- `raiseMin` / `raiseMax` (bounds)
- `clamp(v)` helper that rounds and constrains to `[raiseMin, raiseMax]`

## Change

Replace the read-only `<span>` (line 326) with an editable `<input type="number">` that:
- Two-way binds to `raiseAmount` via `x-model.number`
- Stays in sync with the slider (both bind to the same `raiseAmount`)
- Clamps to `[raiseMin, raiseMax]` on blur/change to prevent out-of-bounds values
- Respects `raiseMin`, `raiseMax`, and `step=1` via HTML attributes for spinner buttons / browser validation
- Matches the existing visual style (mono font, tabular nums, white text, right-aligned, fixed width)
- Selects all text on focus for quick overwriting

## Implementation Steps

### 1. Replace the display span with a number input

In `web/templates/room.html`, replace line 326:

```html
<span class="text-sm font-black font-mono text-white tabular-nums w-16 text-right" x-text="raiseAmount"></span>
```

with:

```html
<input type="number"
       :min="raiseMin" :max="raiseMax" step="1"
       x-model.number="raiseAmount"
       @blur="raiseAmount = clamp(raiseAmount || raiseMin)"
       @keydown.enter="raiseAmount = clamp(raiseAmount || raiseMin); $event.target.blur()"
       @focus="$event.target.select()"
       class="text-sm font-black font-mono text-white tabular-nums w-16 text-right bg-slate-900 border border-slate-700 rounded px-1 py-0.5 focus:outline-none focus:border-indigo-500 [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none">
```

Key behaviors:
- `x-model.number` keeps the slider and input synced via the shared `raiseAmount` state
- `@blur` and `@keydown.enter` clamp the value (handles typed-out-of-range values and empty input)
- `@focus="$event.target.select()"` makes it easy to retype the whole value
- Spinner button styles are stripped (`[appearance:textfield]` + webkit overrides) since presets cover quick adjustments

### 2. Verify guards in send()

The existing `send()` method (line 260-269) already clamps with `Math.max(min, Math.min(this.raiseMax, this.raiseAmount))`, so submitted bets remain valid even if the user somehow bypasses input clamping. No changes needed.

### 3. Visual layout check

Width `w-16` (64px) currently fits up to 5 digits ("99999"). Confirm this is enough for max stack sizes; if stacks can exceed 5 digits, bump to `w-20`. Keep slider on `flex-1 min-w-[80px]` so it absorbs the freed space gracefully.

## Testing

Manual tests in the browser at `/room/<id>`:

1. **Typing a valid value** — Type `50` while raise controls are visible. Slider thumb should move to 50. Submitting raise should send `amount: 50`.
2. **Typing below min** — Type `1` when `raiseMin=20`. On blur, value snaps to 20.
3. **Typing above max** — Type `99999` when `raiseMax=500`. On blur, value snaps to 500.
4. **Empty input** — Clear the field and blur. Value snaps to `raiseMin`.
5. **Enter key submits** — Type `30`, press Enter. Input blurs and value is clamped. (Does not trigger raise submission; user still clicks the Raise button.)
6. **Slider + input sync** — Drag slider to 75. Input shows `75`. Click `½ Pot` preset. Both update together.
7. **Decimal/non-numeric input** — Browser blocks non-numeric on `type="number"`. `x-model.number` coerces to number; clamp rounds via `Math.round` inside `clamp()`.
8. **Mobile/touch** — Number input shows numeric keyboard on mobile devices.

No backend changes. No Go tests needed (server-side validation already exists in the action handlers).

## Out of Scope

- Keyboard shortcut to focus the input (e.g. `r` to raise).
- Submitting the raise directly with Enter from the input (current Enter behavior only clamps; explicit click on Raise button stays required to avoid misfires).
- Increment/decrement buttons beside the input (presets already cover common sizings).

## Files Touched

- `web/templates/room.html` — single line replacement (line 326) within the raise sizing controls block.
