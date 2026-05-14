# Phase 3 — Hub & Transport

The concurrency and networking layer. After this phase, real WebSocket clients can connect to a real `Room` running a real `Match`, even if the protocol still ships placeholder JSON. Phase 4 fills in real projection.

## Dependencies

- **Phase 2** — `Match`, `Apply`, `Action`, `Event` exist and work.
- This phase can use a **stub projection** that ships a debug-format dump of the match state. Phase 4 replaces it with the real `Snapshot`.

## Required context

- [`../task.md`](../task.md) §3 (file structure — `internal/hub/`, `internal/server/`)
- [`../task.md`](../task.md) §4 (Transport types — `PlayerAgent`, `Room`, `InboundMessage`)
- [`../task.md`](../task.md) §6 (Concurrency & message flow — room loop, broadcast, joining/disconnect/reconnect)
- Import direction rule from [`../task.md`](../task.md) §3: `game ← protocol ← hub ← server`. The hub may import game and protocol, never the other way.

## Goal

A `Hub` that hosts multiple concurrent `Room`s, each running a `Match` in its own goroutine, fed by `PlayerAgent` instances that own real WebSocket connections. Reconnect by session token works; disconnect leaves the player's chair intact until timer expiry.

## Tasks

1. **Hub** (`internal/hub/hub.go`)
   - `Hub` struct: registry of active rooms (map keyed by `RoomID`), mutex for the registry only.
   - `(h *Hub) CreateRoom(...) *Room` — spawns a `Room` goroutine, registers it, returns the handle.
   - `(h *Hub) JoinRoom(roomID, playerID string, conn *websocket.Conn)` — looks up room, creates a `PlayerAgent`, hands off.
   - `(h *Hub) ListRooms() []RoomSummary` — read-only view for the lobby.

2. **Room** (`internal/hub/room.go`)
   - `Room` struct (per [`../task.md`](../task.md) §4) with the main `select` loop:
     ```go
     for {
       select {
       case msg := <-r.Inbox:    /* parse, Apply, broadcast */
       case <-ticker.C:           /* CheckTimers, broadcast if any events */
       case <-r.Done:             return
       }
     }
     ```
   - `(r *Room) broadcast(events []game.Event)` — projects per seat, writes to each agent's `Send` channel. Panics on projection error (programmer bug). Drops frame on `Send` channel backpressure (recoverable).
   - `(r *Room) AddAgent(agent *PlayerAgent)` — race-free addition (must go through `Inbox` or a registration channel; the room loop is the only mutator).
   - `(r *Room) RemoveAgent(playerID string)` — mark disconnected; does NOT remove the underlying `PlayerState` from `Match`.

3. **PlayerAgent** (`internal/hub/agent.go`)
   - `PlayerAgent` struct (per [`../task.md`](../task.md) §4).
   - `readPump`: reads frames from WS, wraps them in `InboundMessage{PlayerID, Payload}`, pushes to `Room.Inbox`. On read error, signals the room and exits.
   - `writePump`: drains the `Send` channel, writes to WS. On write error, signals the room and exits.
   - **No game logic. No protocol logic.** It only moves bytes.

4. **WebSocket upgrade** (`internal/server/ws.go`)
   - HTTP handler that upgrades to WS, reads the session cookie, looks up the room, calls `hub.JoinRoom(...)`.
   - Sets `agent.RoomID` here.

5. **Sessions** (`internal/server/session.go`)
   - Cookie-based identity issued on first lobby visit. Session token → `PlayerID` mapping.
   - Reconnect support: same `PlayerID` from a different WS connection replaces the agent in the room without disturbing `Match`.
   - Token storage: in-memory map for the PoC; document where production would swap to a store.

6. **Heartbeat / disconnect** (`internal/hub/agent.go`)
   - WebSocket ping/pong every N seconds.
   - On N missed pongs, agent's `readPump` exits → room marks the player disconnected.
   - The player's turn timer (Phase 7) decides when the disconnect becomes a fold/auto-action.

7. **Stub projection** (`internal/protocol/projection.go`)
   - Until Phase 4 ships real projection, return a dev-friendly JSON dump (e.g., the full `Match` JSON-marshaled). This is **for development only** — leaks hidden state. Mark loudly with a comment and gate behind a build tag or env flag if convenient.
   - Phase 4 replaces this with proper redaction.

## Tests

- **Stub-agent tests** in `internal/hub/`: build a `Room` with in-memory agents (no real WS) and drive a full hand via `Inbox`. Assert that broadcasts fire and reach all agents.
- **Reconnect test:** same `PlayerID` from a fresh agent should pick up the session and receive the latest snapshot.
- **Slow client test:** one agent's `Send` channel is full; the room continues serving others; the slow agent gets the next frame, missed frames are dropped.
- **WS smoke test:** spin up the HTTP server, connect a real WS client, send/receive at least one message round-trip. Doesn't have to drive a full game — proves the wiring works.

## Acceptance criteria

- A real WS client can connect, send a JSON action, and receive a JSON response. The response shape can be the stub dump — Phase 4 fixes the shape.
- `Match` mutations only happen inside the `Room` goroutine.
- Killing a WS connection does not panic, does not corrupt `Match`, and does not auto-fold the player.
- Reconnecting with the same session token resumes the seat.

## Gotchas

- **The Room goroutine is the only writer of `Match`.** Don't add helpers that read `Match` from outside the goroutine. If `ListRooms` needs match info, copy summary data into the registry, or send a query through `Inbox`.
- **Adding/removing agents must be serialized through the room.** A `register chan *PlayerAgent` on the Room (in addition to `Inbox`) is the cleanest way; or wrap registration as a special `InboundMessage`.
- **`PlayerAgent.RoomID` is set during WS upgrade**, not at construction. The agent struct exists briefly without it.
- **Buffered `Send` channels:** size matters. Too small and you drop frames frequently; too large and slow clients lag the Room. Start with 16; tune later.
- **Don't leak goroutines on disconnect.** Both `readPump` and `writePump` must exit cleanly; the `Done` channel is the canonical kill switch.
- **Stub projection leaks everything.** Don't ship Phase 3 to anyone outside the dev box without Phase 4.

## Open questions touched

- **Turn timer policy** ([`../task.md`](../task.md) §9): `CheckTimers` is called on the room ticker, but the policy lives in Phase 7. For now, `Match.CheckTimers()` returns nil — disconnects do nothing automatic.
