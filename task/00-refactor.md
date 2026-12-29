# Trucker: refactors we may do someday

None of these is needed now. Each one says when to pick it up.

## 1. Event sourcing

**When:** payments, accounts, a database or more than one server.

**Today:** `Match` is the truth. `Apply` changes it and returns events. `Event.IsDomain()` marks the events that replays keep. Everything lives in memory.

**Goal:** the event log is the truth, and `Match` is a fold over it. This gives crash recovery, replays and an audit trail of every chip.

Steps:

1. Make every change to `Match` show up in a domain event, including the deal and the hidden muestra.
2. Write `Fold(events) *Match`. After each `Apply`, compare the fold with the live match and log differences. Run it for a week.
3. Build `Match` from the fold.
4. Append each event to a store (`room_id, seq, kind, payload, ts`). On startup, fold each room.
5. Save a snapshot every N hands if recovery gets slow.

**Cost:** from then on, no change to `Match` without an event.

## 2. Each state owns its data

**When:** a new variant or betting round does not fit the current model.

**Today:** truco betting is split into `PreFlopBlindState` and `MidHandTrucoRaiseState`, and `BettingRoundSnapshot` holds the suspended round. But `Match` still has `Stage` next to `StateID`, and only some pairs are valid. `ActorSeat`, `CurrentBet`, `LastRaiserSeat` and `OpenRaiserSeat` live on `Match` even in states that do not use them.

**Goal:** one state field. Each state holds only its own data.

Steps:

1. Move the betting fields from `Match` to the states that use them. The projection reads them through accessors.
2. Move the envido snapshot into the envido states.
3. Remove `Stage`. The trick index goes on the states that need it.

**Cost:** about 500 lines use these fields, most of them in tests.

## 3. Typed seats and trick results

**When:** a missed `255` check causes a bug, or before refactor 2, which touches the same lines.

**Today:** `255` means "no seat" in `ActorSeat`, `LastRaiserSeat`, `OpenRaiserSeat`, `Winner`, the blind seats and the seat helpers. In a trick result, `rules.Parda` and `rules.Unresolved` are also magic seat numbers.

**Goal:** the type says when there is no seat.

```go
type Seat uint8
type OptSeat struct { Seat Seat; OK bool }

type TrickOutcome struct {
    Kind   TrickOutcomeKind // Won, Parda, Unresolved
    Winner Seat             // only when Won
}
```

Steps:

1. Add the types. Move one field at a time.
2. Replace the winner in `TrickResult` with `TrickOutcome`. Remove `Parda` and `Unresolved`.
