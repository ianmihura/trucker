# AggressiveBrain

**File:** `internal/bot/brain_aggressive.go`

## Personality

Always applies maximum pressure. Assumes the opponent is weak until proven otherwise. Wants every hand to go to showdown — and on its terms.

## Behaviour

### Truco Betting

- **Raise** whenever possible, sizing 2–4 BB (randomised slightly to avoid being purely predictable).
- If Raise is not available and Call is: call any bet, even large ones.
- Never check if a bet is possible.
- Fold only when Fold is the only remaining action (no Call or Check available).

### Envido Betting

- Always announce the true score.
- Raise any envido where score >= 20.
- Bluff-raise 30% of the time even when score < 20, sizing 2–4 BB.
- Never fold envido.

### Card Play

- **Leading:** always play the best card in hand.
- **Responding:** play the weakest card that still beats the opponent (conservation is fine). If nothing beats it, play worst card.
- **RaiseTruco / RaiseEnvido:** trigger any round of raising available, regardless of hand strength.

## Implementation Notes

- Does not need state — pure function of current view.
- The bluff-raise in envido uses a deterministic threshold (e.g. `view.Pots.Main % 3 == 0`) rather than `rand` so behaviour is reproducible across runs.
- Should not reference `handStrength` or `evalHand` for bet decisions (only for card play), to keep the "aggressive regardless" character.
