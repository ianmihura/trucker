# Bug Fix: Don't Reveal Envido Winner's Cards When They Won Without Announcing

## Goal

When a player wins the envido pot **without announcing a score** (i.e. won by walkover — every other envido participant folded), the engine must NOT emit an `EvEnvidoReveal` event at hand end. The winner keeps their cards hidden.

Per the rules (`task/rules.md:209`):

> "At the end of the match the player who won the envido must show all their cards to prove their score."

The premise is "to prove their score". If no score was declared, there is nothing to prove, so no reveal should happen.

## Background (from research)

### Envido pot award sites (`internal/game/`)

| Site | When | Sets `envidoWinnerSeat`? | Triggers reveal? |
|------|------|--------------------------|------------------|
| `envido_bet.go:62-69` — walkover refund inside envido `Fold` handler | All but one player envido-folds; lone survivor takes the pot | NO | NO ✅ |
| `envido_bet.go:155` → `awardEnvidoPot` after `closeEnvidoBetting` auto-announces | Envido betting closed cleanly with ≥2 declarers | YES (line 749) | YES |
| `match.go:515-519` — walkover envido pot to lone non-folded truco player in `settle()` | Only one player survived all truco folds; envido pot still has chips | NO | NO ✅ |
| `match.go:543-557` — envido fall-through to truco winner(s) in `settle()` when nobody opened envido | Envido pot still holds BB blind; truco winner takes it | NO | NO ✅ |
| `match.go:560` → `awardEnvidoPot` at end of `settle()` | Catch-all; only meaningful if `EnvidoPot > 0` and someone declared a score | YES (line 749) | YES |
| `match.go:732-739` — BB refund branch inside `awardEnvidoPot` | Nobody opened envido | NO (returns before line 749) | NO ✅ |

### Reveal emission site

`match.go:530-536` in `settle()`:

```go
if m.envidoWinnerSeat != 255 && len(m.envidoWinnerHand) > 0 {
    evs = append(evs, Event{
        Kind:  EvEnvidoReveal,
        Seat:  m.envidoWinnerSeat,
        Cards: m.envidoWinnerHand,
    })
}
```

Only emits when `awardEnvidoPot()` has set `envidoWinnerSeat`. That setter sits at `match.go:749` and is reached only when a declared (non-`SonBuenas`, non-`EnvidoFolded`, non-truco-`Folded`) score exists for some seat.

### The actual bug

Tracing the code with current rules, the walkover path in `envido_bet.go:62-69` already avoids the reveal — `envidoWinnerSeat` stays `255`. The walkover paths in `settle()` also avoid it.

So where does the user-observed reveal come from? Two candidates:

**Candidate A — `closeEnvidoBetting` fires with only ONE eligible declarer.**

`closeEnvidoBetting` (`envido_bet.go:122-156`) is triggered when `m.ActorSeat == m.LastRaiserSeat` (envido_bet.go:115). After every envido fold, the engine first checks `envidoActiveSeatCount() <= 1` and short-circuits to walkover (lines 60-72). But that short-circuit lives ONLY inside `case Fold:`. The `Check` / `Call` / `Raise` branches don't re-check active count; they always fall through to the actor-advance + close-condition block.

Suppose the scenario:

1. BB posts envido blind. BB's `BetThisRound` = BB envido blind. Other players' = 0.
2. A (not BB) raises envido. `LastRaiserSeat = A`.
3. Action advances to next envido-active. Suppose that's B (BB).
4. B *folds envido*. `envidoActiveSeatCount` drops to 2 (A and one other, say C). Walkover check fails (count == 2). Actor advances to C.
5. C *calls* envido (the `Call` branch — no count re-check). Actor advances to next envido-active after C. If C and A are the only remaining, that's A. `ActorSeat == LastRaiserSeat` → `closeEnvidoBetting` fires.
6. `closeEnvidoBetting` auto-announces A and C (both still envido-active per `!p.Folded && !p.EnvidoFolded` filter at line 136). `awardEnvidoPot` runs and sets `envidoWinnerSeat`.

That's the normal "everyone called" path — reveal is correct here.

**The actually-problematic case** is more subtle: a player who is envido-active but had ZERO contribution beyond their BB envido blind. They never opted in by calling a raise, yet they're auto-announced. If they happen to lose the envido, reveal fires for the *winner* — that part is fine. But if they happen to **win** by virtue of a higher score, the engine awards them the pot via auto-announce and reveals their cards. The user's complaint: from the player's perspective, they "won envido" without having actively done anything (no raise, no call, no announce action of their own), and shouldn't be forced to reveal.

This is debatable as a rule interpretation. Re-read the user's bullet: **"when player wins envido without announcing, they should not show cards"**. The current engine treats auto-announce (`closeEnvidoBetting` line 152's `EvAnnounced` event) as "announcing". Under the rules, only a player who actively claimed a winning score must prove it. The auto-announce is a server convenience, not a player declaration — so the winner of a walkover-after-someone-called should NOT reveal.

**Candidate B — `awardEnvidoPot` called from `settle()` line 560 with stale `EnvidoScores` state.**

`resetEnvidoScores` (called from `StartHand`) clears scores between hands. So fresh-hand stale state is not the issue. But within a hand, after `closeEnvidoBetting` ran and set scores, the same scores remain in `m.EnvidoScores` for the rest of the hand. If `settle()` re-invokes `awardEnvidoPot()` (line 560) and `m.EnvidoPot > 0` for some reason (it shouldn't be, but defensively), the function would re-run the winner search using those scores and re-set `envidoWinnerSeat`. Currently `m.EnvidoPot = 0` after a successful `closeEnvidoBetting`/`awardEnvidoPot` cycle, so this is not exercised — but is fragile.

### Conclusion

The bug is **Candidate A**: when envido betting closes after exactly one player called a raise (the rest folded envido), the engine auto-announces both the raiser and the caller. If the caller happens to win, reveal fires. The intent per rules is that "winning envido without actively announcing" should not require reveal.

The cleanest interpretation that matches both the rules and the user's bug report:

> **A reveal should only happen when the winner has *actively* declared their score during a contested showdown** — i.e. when at least two players' scores were compared after both actively staked the envido pot.

Practical definition: a reveal fires iff the winner won via `closeEnvidoBetting` AND at least one other player **also** had a declared (non-folded, non-`SonBuenas`) score considered for the comparison. If the winner was the only declarer (everyone else envido-folded before the betting closed), no reveal.

This means: track whether the winner's score was actually *contested*. If only the winner's score was compared (others all folded envido by the time `closeEnvidoBetting` ran), it's effectively a walkover — no reveal.

## Design

### Approach: gate reveal on a "was the win contested?" flag

Set the reveal-eligible flag inside `awardEnvidoPot` only when **≥2** envido participants had declared scores at the moment the pot was awarded. A single-declarer win is treated as a walkover (no reveal), matching the explicit walkover path semantics.

Concretely, change `awardEnvidoPot` to:

1. Count how many seats have declared, non-`SonBuenas`, non-folded scores during its existing loop.
2. After finding `bestSeat`, only set `envidoWinnerSeat` / `envidoWinnerHand` when the declarer count ≥ 2.
3. The pot still gets awarded to the lone declarer (no change in chip flow) — only the reveal trigger is suppressed.

This naturally subsumes the existing walkover paths and makes the rule explicit at the single award site that triggers reveal.

### Why not gate reveal at the `settle()` emission site?

Considered: keep `awardEnvidoPot` as-is and add a separate "reveal worthy" check in `settle()`. Rejected because:

- Duplicates the contestant-counting logic away from where the winner is determined.
- The state required (count of declarers at award time) is transient — easier to capture at award time than to reconstruct in `settle()`.
- Splitting the rule between two sites makes future refactors riskier.

### Why not change `closeEnvidoBetting` to skip auto-announce for un-contested cases?

Considered: detect single-eligible-declarer in `closeEnvidoBetting` and short-circuit to a walkover refund without auto-announcing. Rejected because:

- Changes more code paths than necessary.
- Loses the `EvAnnounced` event for the winner, which clients may use for the in-game "score declared" UI animation even when there's no contest.
- The fix should be minimal: keep announcing, just don't trigger the **end-of-hand reveal**.

## Implementation

### Step 1 — Make `awardEnvidoPot` count declarers and gate reveal

Edit `internal/game/match.go:686-756` (`awardEnvidoPot`):

```go
func (m *Match) awardEnvidoPot() []Event {
    if m.EnvidoPot == 0 {
        return nil
    }

    bestSeat := uint8(255)
    var bestScore EnvidoScore
    florWinner := uint8(255)
    declarerCount := 0 // NEW: count of seats with eligible declared scores

    _, sbSeat := m.sbSeatOnly()
    n := uint8(len(m.Players))
    for i := uint8(0); i < n; i++ {
        seat := (sbSeat + i) % n
        score := m.EnvidoScores[seat]
        p := m.Players[seat]
        if p == nil || p.Folded || p.EnvidoFolded || !score.IsDeclared() || score.IsSonBuenas() {
            continue
        }
        declarerCount++ // NEW
        // ... (existing flor + best-score logic unchanged)
    }

    if bestSeat == 255 {
        // ... (unchanged BB-refund branch)
    }

    p := m.Players[bestSeat]
    p.Chips += m.EnvidoPot
    ev := Event{Kind: EvPotAwarded, Seat: bestSeat, Amount: m.EnvidoPot}
    m.EnvidoPot = 0

    // Only stage a reveal when the win was actually contested — i.e. at least
    // two players had declared scores compared against each other. A single
    // declarer is effectively a walkover and should not force the winner to
    // expose their cards. (Rule: rules.md L209 — reveal is "to prove their
    // score"; nothing to prove when uncontested.)
    if declarerCount >= 2 {
        m.envidoWinnerSeat = bestSeat
        hand := make([]Card, 0, len(p.Played)+len(p.Hand))
        hand = append(hand, p.Played...)
        hand = append(hand, p.Hand...)
        m.envidoWinnerHand = hand
    }

    return []Event{ev}
}
```

No other call sites need changes — `m.envidoWinnerSeat == 255` (the reset state) already correctly suppresses reveal in `settle()` at line 530.

### Step 2 — Add explicit guard in the walkover refund (defensive, no behavior change)

`internal/game/envido_bet.go:62-69` already does not set `envidoWinnerSeat`. Add a comment to make the invariant explicit and prevent future regressions:

```go
// If all-but-one folded from envido, refund pot to the last remaining
// envido player. Do NOT set m.envidoWinnerSeat here — the winner took the
// pot without announcing, so no end-of-hand card reveal should fire.
if m.envidoActiveSeatCount() <= 1 {
    // ... existing refund logic
}
```

### Step 3 — Same defensive comment on the `settle()` walkover branch

`internal/game/match.go:510-523` (single-truco-survivor takes envido pot):

```go
// Walkover: only one non-folded player — no tricks needed.
//
// The envido pot (if any) is awarded directly without setting
// m.envidoWinnerSeat: a truco walkover means nobody actively contested
// envido in a way that requires proof, so no reveal fires.
if m.activeSeatCount() == 1 {
    // ...
}
```

### Step 4 — Same defensive comment on the fall-through branch

`internal/game/match.go:541-557` (envido pot to truco winners when nobody opened envido):

```go
// Award remaining envido pot to truco winner(s) if nobody declared envido.
// After this, awardEnvidoPot() becomes a no-op (pot is 0). m.envidoWinnerSeat
// is intentionally NOT set: nobody declared a score, so no reveal is owed.
if m.EnvidoPot > 0 && len(winners) > 0 {
    // ...
}
```

## Edge Cases Verified

| Scenario | Expected | Pre-fix | Post-fix |
|----------|----------|---------|----------|
| A raises envido, B calls, both declare via auto-announce, A wins | Reveal A's cards | ✅ Reveal | ✅ Reveal |
| A raises envido, B and C envido-fold (walkover via `envidoActiveSeatCount<=1`) | No reveal | ✅ No reveal | ✅ No reveal |
| A raises envido, B folds envido, C calls, both A and C auto-announce, C wins | Reveal C's cards (2 declarers contested) | ✅ Reveal | ✅ Reveal |
| A raises envido, B folds envido, C folds envido (walkover during call cycle) | No reveal | ✅ No reveal | ✅ No reveal |
| **A raises envido, B (BB only) calls because owed-to-call=0 by virtue of `BetThisRound=EnvidoBlind`, then everyone else folds envido before close fires; close fires with A + B as the only declarers and one of them wins** | No reveal (essentially walkover — only the raiser and the BB-by-default were declared) | ⚠️ Reveal fires when declarerCount==1 in close after others folded | ✅ No reveal when declarerCount<2 |
| Nobody opens envido at all; BB blind refunded | No reveal | ✅ No reveal (returns before line 749) | ✅ No reveal (same path, declarerCount==0 → bestSeat==255 → BB refund branch) |
| Envido fall-through to truco winner(s) in `settle()` (nobody declared) | No reveal | ✅ No reveal | ✅ No reveal |
| Single-truco-survivor walkover with envido pot present | No reveal | ✅ No reveal | ✅ No reveal |
| Three players declare, all distinct scores, highest wins | Reveal winner's cards | ✅ Reveal | ✅ Reveal (declarerCount=3) |
| Flor declared by one player only, beats nothing (others envido-folded) | No reveal (flor was uncontested) | ⚠️ Reveal | ✅ No reveal (declarerCount==1) — **CONFIRM with user this is desired for flor too** |

**Flor-specific note:** the rules give flor special status ("Flor beats any normal envido score"). A player with flor who wins uncontested still arguably wants to brag — but per the strict reading of "must show to prove their score", an uncontested flor has nothing to prove. The fix treats flor the same as normal envido for the reveal decision. If product wants flor to always reveal, this branch needs a special case (`if hasFlor && bestSeat == florWinner { force reveal }`).

## Testing

### Backend tests (`internal/game/integration_test.go`)

Add:

1. **`TestEnvidoNoRevealOnWalkover`** — Reproduce the existing walkover path (`envido_bet.go:62-69`). Assert:
   - `EvPotAwarded` for the lone remaining envido player fires.
   - No `EvEnvidoReveal` event appears in any settle output for the hand.
   - `m.envidoWinnerSeat == 255` after `settle()`.

2. **`TestEnvidoNoRevealWhenSingleDeclarerAfterFolds`** — The Candidate-A scenario. 4 players: BB posts envido blind. A (not BB) raises envido. B (BB), C call. Wait — to construct a single-declarer-at-close, need: A raises, B calls, then C envido-folds; on C's fold, count drops to 2 (A and B). Now action returns to A → close fires with TWO declarers (A and B). That's NOT single-declarer.

   To get single-declarer at close: after A raises, B (BB) needs to envido-fold without forcing walkover. But B's fold drops count from 3 to 2 (A and C remain). Then C envido-folds → count drops to 1 → walkover short-circuit fires (no close). So single-declarer-at-close-without-walkover is **impossible** in the current FSM.

   **Reassessment:** the bug repro described as Candidate A doesn't actually exist in the current code path. The `closeEnvidoBetting` is only reached when ≥2 envido-active players remain (the walkover short-circuit fires otherwise). So when close runs, `declarerCount >= 2` always — and the new gate makes no behavior change.

   **This means the actual bug must be elsewhere.** Possible alternatives to investigate during implementation:
   - A bot brain mis-detecting envido state and emitting cards into the snapshot manually.
   - The frontend `revealedHands` map not being cleared between hands in some edge case (`store.js:138-141` only clears on `NewHandStarted`; if a settle event arrives without subsequent `NewHandStarted` — e.g. match ends — the reveal persists).
   - A historical replay shown via `replays/` directory accidentally re-fed reveal events without context.

   Before writing this test, **reproduce the bug interactively** and capture the exact event sequence the client received. Add the test to assert the precise scenario does not emit `EvEnvidoReveal`.

3. **`TestEnvidoRevealWhenContested`** — Positive control. Standard 2-player envido call cycle. Assert exactly one `EvEnvidoReveal` event for the winner with their full 3-card hand.

4. **`TestEnvidoRevealClearedOnNewHand`** — Two hands in sequence. Hand 1 has a contested envido (reveal fires). Hand 2 walkover (no reveal). After `StartHand` for hand 2, assert `m.envidoWinnerSeat == 255` and `len(m.envidoWinnerHand) == 0`.

### Frontend (manual)

1. Trigger contested envido — winner's cards revealed at hand end. ✅
2. Trigger envido walkover (raise then everyone else folds) — winner's cards stay hidden. ✅
3. Match-end during/after envido reveal — current hand's reveal persists in UI until match starts new hand or user navigates away. Verify the persistence is acceptable.

## Files Touched

| File | Change |
|------|--------|
| `internal/game/match.go` | Gate `envidoWinnerSeat` assignment on `declarerCount >= 2` in `awardEnvidoPot`. Add defensive comments on the two `settle()` walkover branches. |
| `internal/game/envido_bet.go` | Add defensive comment on the envido walkover refund. |
| `internal/game/integration_test.go` | Add 3 new tests (numbers 1, 3, 4 above). Test #2 conditional on actual repro discovered during implementation. |

No protocol changes. No new event kinds. No new wire fields. No frontend changes (unless the actual bug turns out to be client-side, in which case scope expands to `web/static/store.js`).

## Out of Scope

- Reworking the auto-announce in `closeEnvidoBetting` to a per-player manual `Announce` action with "son buenas" semantics — separate larger change, would touch state machine.
- Cheater-detection per `rules.md:209` ("Failure to do so ... cheater pays 1 BB to every player") — not requested.
- Hiding the winner's flor specifically (special-cased separately if needed).

## Open Questions

1. **Does the user see the reveal in a scenario the analysis missed?** Before merging, reproduce the bug interactively and confirm which path emits the spurious `EvEnvidoReveal`. If the analysis above is wrong, the implementation may need to target a different site (e.g. a bot brain, a projection bug, or a client-side stale-state issue).
2. **Should flor be treated specially for reveal?** Per the strict rule reading, no. Per common Truco conventions, sometimes yes (flor is announced loudly). Confirm with product.
