# CardCounterBrain

**File:** `internal/bot/brain_card_counter.go`

## Personality

Builds on SmartBrain but adds two capabilities:
1. **Card-counting (probability):** tracks which cards have been seen and infers the likelihood that the opponent holds specific high-power cards.
2. **Stateful pattern recognition:** remembers opponent actions across hands within the same match, adjusting call/fold thresholds dynamically.

## Card-Counting

### What We See

From `BotView` we can observe:
- Our own hand (3 cards).
- Cards our opponents have **played** (in `Played[]` per seat).
- Opponent's **card count** (how many cards they still hold, via `CardCount`).
- The total deck is 40 cards, 3 per player dealt each hand.

### Inferred Information

- **Seen cards:** our hand + all played cards by any player.
- **Unseen cards:** 40 - seen count.
- **Opponent remaining cards:** opponent's CardCount.
- **Probability that opponent holds a specific unseen high card:** `remainingCopies / unseenCount` where `remainingCopies` is 1 if the card is unseen, 0 if seen.

### Probability-Weighted Hand Strength

Rather than raw `topPower`, compute:

```
adjustedTopPower = topPower * (1 - p_opponent_has_better)
```

Where `p_opponent_has_better` = probability opponent holds any card that beats our best card. This is:

```
p = 1 - Π((unseenCount - unseenBetter - i + 1) / (unseenCount - i + 1)) for i in 1..opponentCardCount
```

Simplify by approximating: `p ≈ 1 - ((unseenCount - unseenBetter) / unseenCount) ^ opponentCardCount`

Adjust `meanPower` similarly to get `adjustedMeanPower`.

### Impact on Decisions

- Replace `topPower` with `adjustedTopPower` in Raise thresholds.
- Replace `meanPower` with `adjustedMeanPower` in Call thresholds.
- When many high cards are visible (played by opponent), confidence in own hand goes up — more aggressive.
- When few high cards are visible, confidence in own hand is discounted — more cautious.

## Stateful Pattern Recognition

### What We Track (per opponent seat)

```
type OpponentModel struct {
    HandsObserved    int
    RaisePreFlop     int    // count of pre-flop raises
    FoldToRaise      int    // count of folds facing a raise
    CallEnvidoBet    int    // count of calls in envido
    RaiseEnvidoBet   int    // count of raises in envido
    LeadBestCard     int    // count of leading a card that beats ours
}
```

Stored on the brain struct:

```
type CardCounterBrain struct {
    models map[uint8]*OpponentModel
    seenCards map[game.Card]bool
}
```

### Per-Hand Reset & Update

At the start of each hand (`Stage == PreFlop && len(view.Seats[].Played) == 0`):
- Reset `seenCards` to only our own hand.

After each opponent action (tracked via `BetThisRound` changes and `Played` changes):
- Update the opponent model counters.

At the end of a hand (`Stage == Settled`):
- Record all played cards from the hand into the model for future probability calculations.

*(The end-of-hand signal is available in the snapshot — when `view.Stage == game.Settled` the bot can observe the full board.)*

### Adaptive Thresholds

Once `HandsObserved >= 3` for an opponent:

| Opponent Pattern | Adjustment |
|---|---|
| RaisePreFlop rate > 0.6 (laggy) | Lower call threshold by 0.10 (call more) |
| RaisePreFlop rate < 0.2 (tight) | Raise call threshold by 0.05 (fold more) |
| FoldToRaise rate > 0.5 (nit) | Bluff-raise 30% of the time |
| CallEnvidoBet rate > 0.7 (station) | Never bluff envido; value-bet thinner |
| LeadBestCard rate > 0.7 | When responding to this opponent, give less credit — they always lead best |

These adjustments apply on top of the card-counting probability adjustments.

## Integration with SmartBrain

CardCounterBrain should **call through** to SmartBrain's decision logic after adjusting the view/eval:

```
func (b *CardCounterBrain) Decide(view BotView) game.Action {
    adjusted := b.adjustView(view)  // apply pattern-based threshold shifts
    ev := b.adjustedEval(view)      // probability-weighted eval
    // delegate to SmartBrain-like decision tree using adjusted values
    return b.decide(adjusted, ev)
}
```

## Files to Modify

- New file: `internal/bot/brain_card_counter.go`
- No changes to `brain.go` (the `Brain` interface already supports stateful implementations).
- Optionally extract `evalHand`/`potOdds`/`raiseAmount` from `brain_smart.go` into a shared `eval.go` so `CardCounterBrain` can reuse them without depending on `SmartBrain`.

## Testing

- Unit test the probability formula: given N unseen cards and M unseen high cards, verify `adjustedTopPower` is computed correctly.
- Unit test pattern adjustments: given an `OpponentModel` with known stats, verify thresholds shift in the expected direction.
- Integration test: run a 10-hand match against a known opponent and verify the model accumulates stats.
