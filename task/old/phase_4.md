# Phase 4 — Protocol & Projection

The wire protocol layer. Replaces Phase 3's stub projection with real per-seat redaction. After this phase, no client can see what they shouldn't, by design — the type system makes it structurally impossible.

## Dependencies

- **Phase 2** — `Match` types must be stable.
- **Phase 3** — `Room` and `PlayerAgent` exist with stubs in place.

This phase can technically be developed in parallel with Phase 3, but Phase 3 needs *some* projection (even a stub) to function. Order chosen here matches [`../task.md`](../task.md) §8.

## Required context

- [`../task.md`](../task.md) §4 (Wire types — `Snapshot`, `SelfView`, `OpponentView`)
- [`../task.md`](../task.md) §7 (Communication Protocol — full JSON examples for both directions)
- [`../task.md`](../task.md) §4 explicit exclusions: `Match.Deck`, `Match.History`, opponents' `Hand`, undeclared envido scores.

## Goal

The wire surface — `STATE_UPDATE` and `ERROR` messages, plus action parsing — handled by `internal/protocol/`. The `protocol.Project` function takes a `*Match`, a seat, and a slice of events, and returns a fully-redacted `Snapshot` ready for JSON encoding.

## Tasks

1. **Wire types** (`internal/protocol/outbound.go`)
   - `Snapshot`, `SelfView`, `OpponentView`, `Pots` per [`../task.md`](../task.md) §4.
   - Stable JSON tags. Snake-case on the wire (`your_seat`, `card_count`, etc.).
   - **Critical:** `OpponentView` has **no `Hand` field**. There is no field to populate, so leaks become structurally impossible.
   - `EnvelopeStateUpdate{Type: "STATE_UPDATE", ...Snapshot}` and `EnvelopeError{Type: "ERROR", Code, Message}` for top-level message shapes.

2. **Inbound parsing** (`internal/protocol/inbound.go`)
   - `ParseAction(payload []byte, playerID string) (game.Action, error)`.
   - For most actions: Decode JSON and **server-attach the seat** by mapping `playerID` → current seat.
   - For `Sit` action: Decode JSON and use the `seat` field provided by the client as the *target* seat. Verify the `playerID` is not already seated.
   - Validation: known `Kind`, required fields per kind.
   - Return a typed error on bad shape (becomes an `ERROR` envelope).

3. **Projection** (`internal/protocol/projection.go`)
   - `Project(m *game.Match, seat int, events []game.Event) ([]byte, error)`.
   - Build a `Snapshot`:
     - `you` from `m.Players[seat]` (full `SelfView`). If `seat == 255` (spectator), `you` is `nil`.
     - `opponents` from every other non-nil seat (as `OpponentView`s, no `Hand`).
     - `valid_actions` = `m.CState.ValidActions(m, seat)` — **this player's** actions.
     - **Spectator Actions:** If `seat == 255`, `valid_actions` includes `Sit` if any seat in `m.Players` is nil.
     - `events` filtered to public events: `Dealt` events must be redacted to remove card data for everyone except the recipient, or better, the `Dealt` event is emitted without card data and the client reads cards from the `you` block.
     - Strip undeclared envido scores: only include entries that have been announced.
   - JSON-marshal and return bytes.
   - **Never** include `m.Deck`, `m.History`, or any opponent's `Hand`.

4. **Outbound encoding** (`internal/protocol/outbound.go`)
   - `EncodeError(code, message string) []byte` — small helper for error frames.
   - Keep marshaling concentrated here; don't `json.Marshal` from the room.

## Tests

- **Redaction tests:** for each opponent seat, assert that the projected JSON contains no card from that opponent's hidden hand. Use a deck where every card is unique and grep the output for the hidden cards' representations — hard pass / fail.
- **`Deck` and `History` exclusion:** assert the projected JSON contains no field named `deck` or `history`.
- **Self-view completeness:** the player's own hand round-trips correctly through projection.
- **`valid_actions` correctness:** parametric test — for several `(state, actor_seat, viewing_seat)` tuples, assert the projected `valid_actions` is correct (empty when not your turn; matches `CState.ValidActions(m, seat)` when it is).
- **Inbound parse:** valid action JSON parses; missing required fields error; unknown kinds error.
- **Round-trip:** sample inbound JSON → `Action` → `Match.Apply` → events → `Project` → expected outbound JSON.

## Acceptance criteria

- Phase 3's stub projection is removed. The Room loop calls `protocol.Project` for real.
- Redaction tests pass: no hidden hand information appears in any projected snapshot.
- A real WS client receives well-formed `STATE_UPDATE` and `ERROR` messages matching the schema in [`../task.md`](../task.md) §7.
- `internal/protocol/` imports only `internal/game/`, never `internal/hub/` or `internal/server/`.

## Gotchas

- **Server-attach the seat.** Never trust a seat field from the client. The room knows who sent the bytes (via session-bound `PlayerID`). `ParseAction` returns an `Action` with `Seat` set from that authority.
- **Projection per seat is per call.** Each `Project` call rebuilds the whole `Snapshot`. Don't try to be clever and cache — the cost is negligible for 4–9 players, and caching introduces invalidation bugs.
- **Events are public-by-design.** If you ever add an event kind that carries private info (e.g., `CardDealtToSeat{seat, card}`), you must filter it per recipient in `Project`. The `Dealt` event specifically must not leak cards — either it carries no cards (public fact that deal happened) or its `Cards` field is zeroed for everyone but the owner.
- **Marshaling must not fail on valid inputs.** If `json.Marshal` errors, it's a bug in the wire types (e.g., a circular reference). Phase 3's broadcast panics on projection error — that's intentional, don't soften it.
- **JSON key naming:** the example in [`../task.md`](../task.md) §7 uses snake_case. Match it exactly; the Alpine.js client in Phase 6 will hard-code these keys.

## Open questions touched

None directly. Side pots and timer policy don't affect projection shape.
