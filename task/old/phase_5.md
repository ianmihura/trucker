# Phase 5 — Lobby (HTMX)

The browser entry point. Player visits the site, picks a name, sees a list of rooms, creates one or joins one, and gets handed off to the WebSocket-backed game table.

## Dependencies

- **Phase 3** — `Hub` exposes `CreateRoom`, `ListRooms`, `JoinRoom`.
- **Phase 4** — Session token format is stable; the lobby and game table must agree on it.

## Required context

- [`../task.md`](../task.md) §1 (tech stack — HTMX + Tailwind, server-rendered)
- [`../task.md`](../task.md) §3 (file structure — `web/templates/`, `internal/server/http.go`)
- [`../task.md`](../task.md) §6 (joining mid-hand: spectator until next deal)

## Goal

A small set of HTML routes that lets a user create or join rooms, with no client-side framework — just HTMX swaps. Once they "Sit" at a room, the page upgrades to the WebSocket-driven Phase 6 table.

## Tasks

1. **HTTP routes** (`internal/server/http.go`)
   - `GET /` — homepage; if no session cookie, prompt for a name (just a form). On submit, issue a session cookie and redirect to `/lobby`.
   - `GET /lobby` — list of rooms (HTML table). HTMX-polled every few seconds via `hx-get`.
   - `POST /rooms` — create a new room; redirect to `/rooms/{id}`.
   - `GET /rooms/{id}` — the room page. Shows seat layout; an empty seat is a "Sit" button that opens the WS connection.
   - `GET /rooms/{id}/snapshot` — server-rendered HTMX fragment showing the current room state (occupied seats, chips, etc.) for spectators not yet sitting. Polled or pushed via HTMX SSE if simpler.

2. **Templates** (`web/templates/`)
   - `layout.html` — base layout with Tailwind output linked.
   - `lobby.html` — room list partial (HTMX target).
   - `room.html` — empty-room view; renders seats and "Sit" buttons.
   - `name_form.html` — first-visit name capture.

3. **Sessions** (already exists from Phase 3)
   - First visit: issue a UUID-based session cookie, store `{sessionID → PlayerID, Name}` in the session store.
   - "Sit" hits an endpoint that records intent (`SeatRequest{roomID, sessionID, seat}`) and returns the WS upgrade URL.

4. **Sit → WS handoff**
   - Either: HTMX `hx-on::after-request` opens a WS connection from the server-rendered button; the WS upgrade reads the cookie and lookups the seat assignment.
   - Or: the room page already has a WS open in spectator mode; "Sit" sends a typed action that promotes the spectator to a player.
   - Pick one; the second is cleaner because it uses the same connection.

5. **Tailwind setup**
   - Tailwind CLI generates `web/static/tailwind.css` from the template files.
   - Either build at deploy time (Phase 7's Dockerfile) or commit a pre-built CSS — pick one for the PoC.

## Tests

- **HTTP smoke tests:** create a room via `POST /rooms`, list it via `GET /lobby`, fetch the room page.
- **Session test:** first request without a cookie redirects to the name form; subsequent requests with the cookie identify the player.
- **HTMX swap test:** load `/lobby`, then create a room in another goroutine; the next HTMX poll picks it up.

## Acceptance criteria

- A user can: visit the site → enter name → see lobby → create or join room → end up at the room page with a working "Sit" button.
- No JavaScript framework (just HTMX + Alpine for the table). Lobby works with JS disabled if HTMX is the only enhancement.
- Server-rendered HTML; no client-side templating.

## Gotchas

- **HTMX poll vs SSE vs WebSocket for the lobby:** start with simple polling (`hx-trigger="every 3s"`). SSE is only worth it if room-list churn becomes high. Don't over-engineer.
- **Sessions vs identities:** a session cookie identifies the *browser*, not the *player*. If the same player opens a second tab, decide: same identity, or new player? PoC choice: same identity (re-use `PlayerID` per session).
- **Room visibility:** all rooms are public for the PoC. Private rooms / passwords are not in scope.
- **Don't leak room state in the lobby snapshot.** `GET /rooms/{id}/snapshot` for a non-seated viewer should use the same projection logic as the WS — i.e., spectator view, no hidden hands. If you render server-side from `Match` directly, you bypass projection. Don't.
- **CSRF for `POST /rooms`:** standard Go form CSRF token. Don't skip it just because it's a PoC.

## Open questions touched

- **Mid-hand join semantics** ([`../task.md`](../task.md) §6): a player who sits mid-hand becomes a spectator until next `StartHand`. The lobby doesn't need to know this — the room handles it. But the UI should communicate "waiting for next hand" clearly.
