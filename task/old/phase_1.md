# Phase 1 — Cards & Rules

Pure logic package. No FSM, no goroutines, no I/O. Everything in this phase is a function from inputs to outputs and trivially unit-testable.

## Dependencies

None. This is the foundation.

## Required context

- [`../task.md`](../task.md) §3 (file structure — see `internal/game/` and `internal/game/rules/`)
- [`../task.md`](../task.md) §4 (Core Types — `Card`, `Suit`, `Rank`)
- [`../trucker-reglas.md`](../trucker-reglas.md) — game-specific rule deltas (flor, triple parda, muestra, etc.)
- [`../fsm.md`](../fsm.md) — for context on how rules are consumed
- [`../example/`](../example/) — reference truco implementation; the `truco` subpackage there is a reasonable template for hierarchy/envido

## Goal

A `internal/game` package that, given any hand of Spanish cards (with optional muestra), can answer:
- "Which of these two cards wins a trick?"
- "What's the envido score of this hand?"
- "Does this hand have a flor? If so, what's its score?"
- "Across these 3 tricks, who won the hand?"

…with extensive unit tests.

## Tasks

1. **Types** (`internal/game/card.go`)
   - `Suit` enum: `Espada`, `Basto`, `Oro`, `Copa`
   - `Rank` type (1–7, 10–12 — Spanish deck has no 8 or 9)
   - `Card` struct with stable JSON serialization

2. **Deck** (`internal/game/deck.go`)
   - Build the 40-card Spanish deck
   - Shuffle (use `math/rand/v2`; accept a `*rand.Rand` for deterministic tests)
   - Deal N cards to K players + reserve the muestra slot

3. **Card hierarchy** (`internal/game/rules/hierarchy.go`)
   - `Beats(a, b Card, muestra *Card) bool` — true if `a` beats `b` in a trick
   - Encode the 4 "bravo" cards (1-Espada, 1-Basto, 7-Espada, 7-Oro) at the top
   - Encode the muestra hook: if a muestra is set, the rank that matches the muestra rank gets promoted (Uruguayan "pieces"). Argentine play passes `nil` muestra and ignores this branch.
   - Document parda (tie) — return value or sentinel

4. **Envido scoring** (`internal/game/rules/envido.go`)
   - `Score(hand []Card, muestra *Card) int` (returns 0–33)
   - Two cards of the same suit: 20 + sum of their values (face cards count 0)
   - No same-suit pair: highest single-card value

5. **Flor detection** (`internal/game/rules/flor.go`)
   - `HasFlor(hand []Card, muestra *Card) bool` — three cards of the same suit
   - `FlorScore(hand []Card, muestra *Card) int` — for comparing two flors
   - Document: a flor always beats any envido (strictly superior, not a tiebreaker — see [`../trucker-reglas.md`](../trucker-reglas.md))

6. **Trick & hand resolution** (`internal/game/rules/trick.go`)
   - `TrickWinner(plays []Card, muestra *Card) (winner int, parda bool)` — winner index or `parda=true`
   - `HandWinner(tricks [3]TrickResult, folded []bool) []int` — slice of winners (single winner usually; multiple = triple parda split)
   - Encode parda chains: parda in trick 1 → trick 2 winner takes the hand; parda in trick 1+2 → trick 3 winner; parda in trick 2 or 3 → trick 1 winner takes the hand; etc.
   - Triple parda (3 distinct trick winners, one each): pot splits among the 3
   - Folded players' cards "lose value" — their tricks revert to next-best

## Tests

Tests are cheap because everything is pure. Aim for **>90% coverage** of `internal/game/rules/`.

- **Hierarchy:** Table-driven; cover all 4 bravo cards beating everything below; same-rank-different-suit ties; muestra promotion.
- **Envido:** Table-driven; cover same-suit pairs, no-pair hands, face-card-only hands (score 0–9), exactly-33 cases, muestra contribution.
- **Flor:** Detect flor on every same-suit triplet; rank between two flors of same/different suits; muestra-flor edge cases.
- **Trick winner:** All 4-player permutations for sample hands; explicit parda cases.
- **Hand winner:** Triple parda (3 distinct winners); parda chains; one-fold-but-others-keep-tricks scenarios.

## Acceptance criteria

- All listed files exist with the documented public API.
- `go test ./internal/game/...` passes.
- `go test -cover ./internal/game/rules/...` reports >90%.
- No imports from other internal packages — `internal/game/` has zero internal dependencies.

## Gotchas

- **Spanish deck has no 8 or 9.** Card values jump 1–7 then 10–12.
- **Bravo card order matters:** 1-Espada > 1-Basto > 7-Espada > 7-Oro > all others. Hard-coded; no algorithmic ordering will get this right.
- **Envido face cards count 0**, but they still count toward "highest single card" if no pair. A hand of [10-Oro, 11-Copa, 12-Basto] scores 0 (highest face card), not 30.
- **Muestra contribution to envido is a separate rule** - for now lets ignore this.
- **Triple parda is rare but real** — it's not the same as "three pardas." It's three tricks each won by a different player.

## Open questions touched

- **Muestra** ([`../task.md`](../task.md) §9): default off, but the API takes `*Card` so the hook is encoded from day one. Don't skip the parameter to "simplify" — adding it later means changing every call site.
