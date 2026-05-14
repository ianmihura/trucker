# SmartBrain Implementation Plan

## Goal

Replace the flat, threshold-driven heuristics of `SemiOptimalBrain` with a
multi-factor evaluation that reasons about pot equity, opponent stack pressure,
trick dynamics, and card conservation across all three tricks.

---

## Shortcomings of SemiOptimalBrain

| Area | Problem |
|---|---|
| Hand strength | Single mean over all cards; ignores the truco hierarchy's huge top-card variance |
| Truco raise sizing | Fixed `BB*2` regardless of pot size or stack depth |
| Card play | Always leads best, always responds with weakest-winning — telegraphs strength |
| Envido | No flor detection; raise sizing ignores pot odds |
| No pot-odds | Never checks call size vs. pot to decide call/fold |
| No trick memory | Ignores cards already played in earlier tricks |
| No stage-specific raise window | Raises truco only on `hs > 0.7`, misses re-raise spots |

---

## SmartBrain Design

### 1. Hand Evaluation (`handEval`)

Replace single `handStrength` with a richer struct:

```go
type handEval struct {
    topPower   float64 // best single card, normalised [0,1]
    meanPower  float64 // mean of remaining cards
    envidoScore int    // rules.Score result
    hasFlor     bool
    trickWins   int    // tricks won so far (from view.Seats)
}
```

- `topPower` drives betting aggressiveness (a single {2,'p'} justifies a raise).
- `meanPower` drives fold/call on weak top card.
- Known played cards are excluded from the mean — they no longer contribute.

### 2. Pot-Odds Helper (`potOdds`)

```go
// potOdds returns the fraction of the pot the caller must invest.
// ratio < 0.25 → almost always call; > 0.5 → need good equity.
func potOdds(callAmount, totalPot int) float64
```

Used in all three states to override pure hand-strength decisions.

### 3. TrucoBetting

**PreFlop:**
- `topPower > 0.85` (power ≥ 16, i.e. {11,'p'} or better) → raise to `max(currentBet, BB) * 3`
- `topPower > 0.65` → raise to `currentBet + BB`
- `meanPower > 0.4` or pot-odds < 0.3 → call/check
- otherwise fold

**Mid-hand (Hand1/Hand2/Hand3 inside TrucoBetting from a RaiseTruco):**
- Consider tricks already won: winning 1 trick already → lower equity threshold to call
- `topPower > 0.6` or `trickWins >= 1` → call
- otherwise fold if facing a call; check if not

**Raise sizing:** always `currentBet + BB` (1 BB step), capped at opponent stack.

### 4. EnvidoBetting

- Compute `envidoScore` and `hasFlor`
- `hasFlor` → always raise to `maxBet + BB*2` (flor is unbeatable)
- `envidoScore >= 29` → raise
- `envidoScore >= 24` → pot-odds check: call if `potOdds < 0.35`, else fold
- `envidoScore >= 20` → call/check only
- below 20 → fold unless checking is free

Raise amount: `maxBet + max(BB, envidoPot/4)`, capped at own chips.

### 5. Card Play (Playing state)

**Leading (no card played yet in trick):**
- Trick 0: lead best card (apply pressure early).
- Trick 1 (Hand2): if already won trick 0, lead *worst* card (deceive / save power).
  If lost trick 0, lead best card (must recover).
- Trick 2 (Hand3): lead best card always (last chance).

**Responding (opponent already played):**
- If we can beat: play `weakestWinning` (conserve power).
- If we cannot beat and this trick is already decided (leading lost trick 0, we need 2):
  dump worst card.
- Otherwise: dump worst card.

**RaiseTruco:** only when `topPower > 0.78` AND we are not already in an all-in situation.

### 6. Trick-context helper (`tricksWon`)

```go
// tricksWon counts tricks won by seat from the Played slices in BotView.
// Returns (myWins, theirWins) from the leading opponent's perspective.
func tricksWon(view BotView, mySeat uint8) (mine, theirs int)
```

Counts a trick as won if the played cards visible in `SeatSummary.Played[i]`
indicate the seat that won (cross-reference power using `rules.TRUCO`).

---

## File Layout

| File | Content |
|---|---|
| `brain_smart.go` | `SmartBrain` struct, `Decide`, all sub-decision methods, helpers |

No new exported types; helpers reuse `contains`, `maxBetThisRound`,
`fallbackAction`, `bestCard`, `worstCard`, `weakestWinning` from `brain_semi.go`.

---

## Testing strategy

- Existing `brain_semi_test.go` patterns can be mirrored in `brain_smart_test.go`.
- Key scenarios to cover:
  - Flor always raises envido
  - Pot-odds drives call with mediocre hand
  - Card conservation: trick-1 win → leads worst in trick-2
  - RaiseTruco only fires on top-power threshold, not mean

---

## Non-goals (out of scope for this iteration)

- Opponent modelling / hand-range inference
- Monte-Carlo rollouts
- Position awareness (heads-up vs multi-way)
- Muestra (UY) card transformation — left as a future upgrade
