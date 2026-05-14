# Phase 6 — Table UI (Alpine.js)

The reactive game table. The browser opens a WS, receives a `Snapshot`, and re-renders the entire UI from it. No client-side state machines, no delta application — every render is a function of the latest snapshot.

## Dependencies

- **Phase 4** — `Snapshot` JSON shape is stable.
- **Phase 5** — User can reach the room page with a WS connection.

## Required context

- [`../task.md`](../task.md) §7 (Communication Protocol — full snapshot shape, event kinds)
- [`../task.md`](../task.md) §4 (Wire types — `SelfView`, `OpponentView`, `Pots`)
- [`../task.md`](../task.md) §2 design principles — especially "Stateless UI" and "valid_actions never inferred client-side."

## Goal

A single-page table experience. Cards render at each seat. The pot grows when bets are placed. Action buttons appear/disappear based on `valid_actions`. A reconnect produces a fully correct UI from the next snapshot — no replay needed.

## Tasks

1. **Layout** (`web/templates/room.html`, `web/static/table.css`)
   - CSS grid with the user's seat at the bottom and other seats arranged anticlockwise around the table (clockwise rendered, but turn order is anticlockwise — the seating displays the truco anticlockwise convention to the user).
   - Center area for: muestra (if any), played cards (current trick), pot displays (main + envido side pot).
   - Each seat shows: name, chip count, card backs (face-down for opponents), played cards, "thinking" highlight when `actor_seat` matches them, fold/grey state.

2. **Alpine store** (`web/static/store.js`)
   - Single `Alpine.store('game', { snapshot: null, events: [], connected: false })`.
   - Re-render entirely from `store.snapshot`. **No derived state in the store** — derive in the templates with `x-text`/`x-if`/etc.
   - On WS message:
     - `STATE_UPDATE`: `store.snapshot = msg`. Push `msg.events` into a transient queue for animation.
     - `ERROR`: show a toast.
   - On WS close: set `connected = false`, attempt reconnect with exponential backoff, present the same session cookie.

3. **Action buttons**
   - `<template x-for="action in $store.game.snapshot.valid_actions">` — render only what the server says is legal.
   - Each button posts a message via `ws.send({action: '...', payload: {...}})`.
   - For raises and announcements, modal/inline numeric input.
   - **Never** infer legality client-side. If the server doesn't return it, don't render it.

4. **Animations** (`web/static/anim.js`)
   - Card-played: animate from the actor's seat to the trick area.
   - Trick-collected: animate cards to the trick winner's seat after a brief delay.
   - Pot-awarded: chip-flow animation toward winner(s).
   - Driven by the `events` array in each snapshot — each event kind has a corresponding animation handler. Unknown events are silently ignored (forward-compat).
   - Use CSS transitions; no animation library.

5. **Reconnect UX**
   - Connection state badge in a corner: "connected", "reconnecting…", "disconnected".
   - During disconnect, the UI freezes the last snapshot but greys it; the user sees the table in its last-known state.
   - On reconnect, the next snapshot rebuilds the UI completely.

6. **Spectator mode** (deferred to Phase 7 polish, but UI awareness now)
   - Snapshots for non-seated viewers will have `you = null` (or absent). The UI should handle that branch cleanly: hide action buttons, show a "spectating" badge.

## Tests

- **Manual smoke:** open four browser tabs, sit at four seats, play a hand. Animations smooth, buttons correct, pot updates.
- **Reconnect:** kill the WS server, observe the UI grey out; restart, observe the UI rebuild. No duplicate cards, no stale chip counts.
- **valid_actions test:** verify that during another player's turn, your action buttons disappear. Don't check this with display:none — actually inspect the DOM and assert no `<button>` matches the action labels.
- **Hidden-hand visual check:** open a tab as Player A, watch Player B's seat. B's hand never appears in the DOM, including in `<template>` blocks waiting for `x-if`. Hidden in JS state, not just CSS.

## Acceptance criteria

- A full hand can be played end-to-end via the UI by 2–4 real users in different browsers.
- The page can be hard-refreshed mid-hand and the UI rebuilds correctly.
- Killing the server and restarting it (with persistent room state) reconnects clients automatically.
- No card or hand information for opponents is present in the page DOM at any time.

## Gotchas

- **Don't store derived state.** If you find yourself computing "is it my turn?" once and caching the result, stop. Compute it inline from `snapshot.actor_seat == snapshot.your_seat`. Caching introduces sync bugs.
- **Animations vs state:** never let an animation drive state. State changes when a snapshot arrives; animations are decorative. If an animation is mid-flight when a new snapshot arrives, the safest move is to cancel the animation and render the new state immediately.
- **Anticlockwise seating display:** truco's turn order is anticlockwise. The table layout must convey this. Putting seat 1 to the left of seat 0 (your seat at bottom) is the convention.
- **Action button race:** the user clicks "Raise" while a snapshot arrives that takes the action away. Detect via `valid_actions` check at send time — but the server will return ERROR anyway, which is the safety net. Show the error politely.
- **Don't trust event ordering across snapshots.** Events in snapshot N happened *before* the state in snapshot N. If snapshot N+1 arrives while you're animating events from N, you can drop the remaining N events safely.
- **Mobile layout** — CSS grid scales fine, but tap targets need to be large enough. Tailwind's `min-h-[44px]` on action buttons is a sensible default.

## Open questions touched

- **Folded players' cards visibility** ([`../task.md`](../task.md) §5): the projection retains `Played` cards for folded players. The UI greys those rows but keeps the cards visible — values are shared info even after a fold.
