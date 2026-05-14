# Phase 7 — End-to-end Polish

The "Phase 6 was technically playable, but Phase 7 is what you'd actually share with friends" phase. Adds turn timers, spectator mode, replay logging, and Docker packaging.

## Dependencies

- All previous phases. Phase 7 doesn't add new architectural pieces — it fills in deferred decisions and operationalizes the system.

## Required context

- [`../task.md`](../task.md) §9 (Open Questions — turn timer policy was deferred to here)
- [`../trucker-reglas.md`](../trucker-reglas.md) — confirm any rules left ambiguous

## Goal

Trucker is shareable. A friend gets a Docker compose snippet, runs it, the URL works, plays a full game, recovers from a flaky network, and can read a replay log if needed.

## Tasks

1. **Turn timers** (`internal/game/match.go`, `internal/hub/room.go`)
   - Per-state timeout values. Suggested defaults:
     - `Playing`: 30s to play a card
     - `TrucoBetting` / `EnvidoBetting`: 20s per action
     - `Announcing`: 15s per declaration
   - `Match.CheckTimers()`: read the per-seat deadline; if expired, dispatch the auto-action for that state and emit `TurnTimedOut` + the auto-action's events.
   - Auto-action policy:
     - `Playing`: auto-play the lowest-rank card. Don't auto-fold from `Playing` — folding mid-hand is a strong move and shouldn't be implicit.
     - Betting states: auto-fold (or auto-check if no chips required to stay).
     - `Announcing`: auto-`son buenas` (cede).
   - Make timeouts configurable per room (Phase 5's room creation form gets a "fast/standard/slow" preset).

2. **Spectator mode** (`internal/protocol/projection.go`)
   - `Project` already handles seat-bound projection. Add a "no seat" branch: when called with `seat = -1`, build a snapshot with `you = nil` and all opponents as `OpponentView`s. This is the spectator view.
   - WS upgrade in `server/ws.go`: if the joining session has no seat in the room, register them as a spectator (read-only `PlayerAgent` with no `PlayerID` mapped to a seat).
   - Phase 6 UI: handle `you === null` by hiding action buttons and showing a "Spectating" badge.

3. **Replay log** (`internal/hub/room.go` + `internal/server/replay.go`)
   - On `HandWon`, dump `Match.History` for that hand to disk: `replays/{room_id}/{timestamp}.json`. Include the final pot distribution and player chip deltas for context.
   - The dump is the action sequence — anyone can replay it through `Match.Apply` to reproduce the hand.
   - For audit only; no UI yet (a future phase could add a "watch replay" feature).

4. **Side pots** — Handled as core logic in Phase 2. Ensure Phase 7's room creation form allows for uneven stacks if desired, as the engine now supports them via `CommittedThisHand`.

5. **Dockerfile + docker-compose** (`Dockerfile`, `docker-compose.yml`)
   - Multi-stage build: Go build stage, Tailwind build stage, runtime stage with the static binary + assets.
   - Compose file: one service, one port, no external deps. Volume for `replays/`.
   - Health check: `GET /healthz` returning 200.

6. **Operational basics**
   - `internal/server/healthz.go` — liveness endpoint.
   - Structured logging (e.g., `slog`) — log level configurable via env.
   - Graceful shutdown: SIGTERM stops accepting new connections, drains in-flight games to a checkpoint (or just lets them finish if short-lived).

## Tests

- **Timeout test:** stub a slow player, advance the room ticker, assert the auto-action fires and the right events are emitted.
- **Spectator test:** join a running room as a spectator, assert no `you` block in any snapshot received.
- **Replay test:** play a hand, dump the log, replay it through a fresh `Match` and verify final state matches.
- **Docker smoke:** `docker compose up`, hit `/healthz`, get 200; play a game in two browser tabs end-to-end.

## Acceptance criteria

- A friend can `docker compose up` and play a complete match against you across the public internet.
- A user disconnecting mid-turn does not stall the game indefinitely — timers fire, hand progresses.
- Replay logs exist on disk for every settled hand and are valid JSON.
- The page survives a server restart cleanly: connections drop, reconnect, snapshot rebuilds.

## Gotchas

- **Timer drift:** the room's 1s ticker is fine for most actions, but for tight timeouts (15s) tick precision matters. Use absolute deadlines stored on the match (`time.Time`), not countdowns; compute remaining at each tick.
- **Auto-fold during your own turn after reconnect:** if a player reconnects 200ms after the timeout fires, they may see a snapshot with their hand already folded. The UI must convey this — a brief "you timed out" toast.
- **Don't re-emit auto-actions in the History.** They're emitted by the FSM as `Action{Kind: AutoFold, Seat: 2}` — keep them distinct from explicit actions for replay clarity.
- **Replay format vs internal Action:** if you ever change the `Action` struct, replays are broken. Either: version the replay format, or never break the schema. For PoC: don't worry, but note it.
- **Docker static binary:** if you use cgo (e.g., for SQLite later), you lose the static-binary perk. For PoC stick to pure Go.

## Open questions touched

- **Turn timer policy** ([`../task.md`](../task.md) §9): resolved here. Defaults specified above; per-room override via lobby form.
- **Side pots:** Resolved in Phase 2.
