# Phase Documentation

Per-phase implementation guides. Each phase is independently testable and ships a working artifact. Read [`../task.md`](../task.md) first for architecture, types, and the FSM model — these phase docs assume that context.

## Phase order

| # | Phase                       | Depends on            | Ships                                      |
|---|-----------------------------|-----------------------|--------------------------------------------|
| 1 | [Cards & Rules](phase_1.md) | —                     | Pure rules package, >90% test coverage     |
| 2 | [FSM](phase_2.md)           | Phase 1               | Headless game engine driveable via `Apply` |
| 3 | [Hub & Transport](phase_3.md) | Phase 2             | WebSocket-backed Room running real games   |
| 4 | [Protocol & Projection](phase_4.md) | Phase 2 (+ Phase 3 shells) | Snapshot type + per-seat redaction |
| 5 | [Lobby (HTMX)](phase_5.md)  | Phase 3, Phase 4      | Web UI for creating/joining rooms          |
| 6 | [Table UI (Alpine.js)](phase_6.md) | Phase 4, Phase 5 | Reactive game-table UI                     |
| 7 | [Polish](phase_7.md)        | All                   | Timers, spectator, replay, Docker          |

## How to use these docs

- **Reading order:** [`../task.md`](../task.md) → the phase you're starting.
- **Each phase doc has:** dependencies, required context (sections to re-read), goal, tasks, tests, acceptance criteria, gotchas, open questions touched.
- **Open questions** that affect a phase are listed in that phase's doc, with a pointer to [`../task.md` §9](../task.md). Resolve them in the phase that's closest to the implementation.

## Conventions

- Tasks are imperative bullets, ordered roughly by dependency within the phase.
- "Acceptance" means the phase is done — not "perfect", just "this phase's contract is met."
- "Gotcha" calls out something easy to get wrong; not a TODO.
