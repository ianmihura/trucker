# TightBrain

**File:** `internal/bot/brain_tight.go`

## Personality

Extremely selective. Only commits chips with strong holdings. Folds marginal hands immediately. Avoids being trapped in medium-strength spots.

## Behaviour

### Truco Betting — Pre-Flop

- Raise only if `meanPower > 0.70` (strong hand required).
- Call if `meanPower > 0.45` and facing a bet — but never call more than 1/3 of chips.
- Check if allowed and `meanPower > 0.35`.
- Fold everything else (including any hand with `meanPower <= 0.35`).

### Truco Betting — Mid-Hand (after RaiseTruco)

- Raise only if `topPower > 0.85` and already won at least one trick.
- Call if `topPower > 0.60` or ahead by a trick.
- Fold otherwise.

### Envido Betting

- Always announce true score.
- Raise only if score >= 30.
- Call if score >= 24 and facing a bet; check if score >= 24 and no bet.
- Fold any score < 24.
- Never bluff envido.

### Card Play

- **Leading (trick 0):** play best card — establish early strength.
- **Leading (trick 1+ and already won trick 0):** play worst card — protect lead.
- **Leading (trick 1+ and lost trick 0):** play best card — must win this trick or the hand is lost.
- **Responding:** play weakest winning card; if cannot beat, play worst.
- **RaiseTruco:** only if `topPower > 0.78` and not behind in tricks.
- **RaiseEnvido:** never trigger it voluntarily.

## Key Difference from Smart

Smart will call with `potOdds < 0.30` regardless of hand strength. Tight only calls when the absolute hand quality meets a threshold, even if the pot is cheap. This makes Tight exploitable by frequent small bets — but rarely donates chips to big pots.

## Implementation Notes

- Stateless — pure function of current view.
- Uses `evalHand` (from `brain_smart.go`) for `topPower`/`meanPower` — share the evaluation logic rather than duplicating it.
