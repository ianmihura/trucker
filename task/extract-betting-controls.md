# Extract Betting Controls from `room.html` into an Alpine Store

The betting controls section of `web/templates/room.html` (~lines 252–301) is ~130 lines of inline `x-data` that owns raise-amount state, action routing, button labels, and raise math. This is a component-sized chunk of logic embedded in a template — hard to test, hard to read, and duplicating concerns that belong in JS.

---

## Problem

- Raise min/max math is inline (see also `action-info-payload` task — once payloads are populated, this math moves to the server, but the Alpine state still needs a home).
- `x-data` objects in templates can't be unit-tested or reused.
- `room.html` is already ~300+ lines; the inline betting block makes it harder to scan.

---

## Changes

### 1. `web/static/store.js` — add `Alpine.store('table', {...})`

Extract the betting controls state into a second Alpine store:

```js
Alpine.store('table', {
    raiseAmount: 0,
    raiseMin: 0,
    raiseMax: 0,

    init() {
        // populate raiseMin/raiseMax from the current snapshot's action payload
        // (see action-info-payload task)
    },

    setRaiseAmount(v) { this.raiseAmount = Math.min(Math.max(v, this.raiseMin), this.raiseMax) },

    sendAction(kind, amount) {
        // move the action-send logic here from room.html
        const payload = { kind }
        if (amount != null) payload.amount = amount
        $store.game.send(payload)
    },

    canRaise() { return this.raiseMax > this.raiseMin },
})
```

Move any logic currently in the `x-data` expression that computes raise bounds, tracks `raiseAmount`, or routes action sends.

### 2. `web/templates/room.html` — replace inline `x-data` with store bindings

Replace the `x-data="{ raiseAmount: ..., ... }"` block with plain Alpine bindings against `$store.table`:

```html
<!-- before -->
<div x-data="{ raiseAmount: 0, raiseMin: ..., raiseMax: ... }">
  <input x-model="raiseAmount" ...>
  <button @click="sendAction('raise', raiseAmount)">Raise</button>
</div>

<!-- after -->
<div>
  <input x-model="$store.table.raiseAmount" ...>
  <button @click="$store.table.sendAction('raise', $store.table.raiseAmount)">Raise</button>
</div>
```

Remove all inline `x-data` that was only there to hold betting state.

### 3. Wire `$store.table.init()` to snapshot updates

In `$store.game`'s snapshot-update handler, call `Alpine.store('table').init()` (or pass the new snapshot) so `raiseMin`/`raiseMax` stay in sync whenever the snapshot changes.

---

## Expected outcome

- The betting controls block in `room.html` is reduced to pure markup with store bindings.
- All betting logic lives in `store.js`, where it is testable and inspectable.
- No behaviour change for the user.
