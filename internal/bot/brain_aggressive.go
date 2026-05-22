package bot

import (
	"trucker/internal/game"
	"trucker/internal/game/rules"
)

// AggressiveBrain always applies maximum pressure. It assumes the opponent is
// weak until proven otherwise, prefers raising over calling and calling over
// checking, and only folds when no other action is available.
//
// Bet decisions are deterministic functions of the current view (no rand) so
// behaviour is reproducible across runs. The brain does NOT consult
// handStrength for bet decisions — only for card play — to preserve the
// "aggressive regardless" character described in the spec.
type AggressiveBrain struct{}

func NewAggressiveBrain() AggressiveBrain { return AggressiveBrain{} }

func (b AggressiveBrain) Decide(view BotView) game.Action {
	action := b.decide(view)
	if contains(view.ValidActions, action.Kind) {
		return action
	}
	return fallbackAction(view)
}

func (b AggressiveBrain) decide(view BotView) game.Action {
	switch view.StateID {
	case game.StateTrucoBetting:
		return b.decideTrucoBet(view)
	case game.StateEnvidoBetting:
		return b.decideEnvidoBet(view)
	case game.StatePlaying:
		return b.decidePlaying(view)
	}
	return fallbackAction(view)
}

// aggressiveRaiseAmount picks a raise size in [2,4] BB without using rand,
// using a deterministic jitter derived from the public match state.
func aggressiveRaiseAmount(view BotView, bbMultiplierBase int) int {
	jitter := (view.Pots.Main + view.Pots.Envido) % 3 // 0..2
	return view.BB * (bbMultiplierBase + jitter)
}

func (b AggressiveBrain) decideTrucoBet(view BotView) game.Action {
	hasRaise := contains(view.ValidActions, game.Raise)
	hasCall := contains(view.ValidActions, game.Call)
	hasCheck := contains(view.ValidActions, game.Check)
	hasFold := contains(view.ValidActions, game.Fold)

	maxBet := maxBetThisRound(view.Seats)

	// Raise whenever possible (2..4 BB).
	if hasRaise {
		amount := aggressiveRaiseAmount(view, 2)
		if amount <= maxBet {
			amount = maxBet + view.BB
		}
		return game.Action{Kind: game.Raise, Amount: amount}
	}

	// Call any bet, even large ones.
	if hasCall {
		return game.Action{Kind: game.Call}
	}

	// Never check if a bet is possible. Reaching here means no Raise and no
	// Call, so Check is the most pressure-preserving non-fold option.
	if hasCheck {
		return game.Action{Kind: game.Check}
	}

	// Fold only when it is the only remaining action.
	if hasFold {
		return game.Action{Kind: game.Fold}
	}

	return fallbackAction(view)
}

func (b AggressiveBrain) decideEnvidoBet(view BotView) game.Action {
	// Always announce the true score when asked.
	if contains(view.ValidActions, game.Announce) {
		fullHand := getFullHand(view)
		score := rules.Score(fullHand, nil)
		return game.Action{Kind: game.Announce, Score: score}
	}

	hasRaise := contains(view.ValidActions, game.Raise)
	hasCall := contains(view.ValidActions, game.Call)
	hasCheck := contains(view.ValidActions, game.Check)

	fullHand := getFullHand(view)
	envidoScore := rules.Score(fullHand, nil)

	ownChips := 0
	for _, s := range view.Seats {
		if s.Seat == view.YourSeat {
			ownChips = s.Chips
			break
		}
	}
	maxBet := maxBetThisRound(view.Seats)

	// Deterministic bluff trigger: ~1/3 of situations, reproducible.
	bluff := view.Pots.Main%3 == 0

	if hasRaise && (envidoScore >= 20 || bluff) {
		amount := aggressiveRaiseAmount(view, 2)
		if amount <= maxBet {
			amount = maxBet + view.BB
		}
		if amount > ownChips && ownChips > 0 {
			amount = ownChips
		}
		if amount <= 0 {
			amount = 1
		}
		return game.Action{Kind: game.Raise, Amount: amount}
	}

	// Never fold envido: prefer Call, then Check.
	if hasCall {
		return game.Action{Kind: game.Call}
	}
	if hasCheck {
		return game.Action{Kind: game.Check}
	}

	return fallbackAction(view)
}

func (b AggressiveBrain) decidePlaying(view BotView) game.Action {
	// Trigger any available round of raising, regardless of hand strength.
	if contains(view.ValidActions, game.RaiseTruco) {
		amount := aggressiveRaiseAmount(view, 2)
		return game.Action{Kind: game.RaiseTruco, Amount: amount}
	}
	if contains(view.ValidActions, game.RaiseEnvido) {
		amount := aggressiveRaiseAmount(view, 2)
		return game.Action{Kind: game.RaiseEnvido, Amount: amount}
	}

	if !contains(view.ValidActions, game.PlayCard) || len(view.YourHand) == 0 {
		return fallbackAction(view)
	}

	// Determine trick index: PreFlop=0, Hand1=0 (trick 0), Hand2=1, Hand3=2.
	trickIdx := max(int(view.Stage)-1, 0)

	// Find the lead card in the current trick from any non-folded opponent.
	var leadCard *game.Card
	for i, s := range view.Seats {
		if s.Seat == view.YourSeat || s.Folded {
			continue
		}
		if len(s.Played) > trickIdx {
			c := view.Seats[i].Played[trickIdx]
			leadCard = &c
			break
		}
	}

	if leadCard == nil {
		// Leading: always play the best card.
		best := bestCard(view.YourHand)
		return game.Action{Kind: game.PlayCard, Card: &best}
	}

	// Responding: play weakest card that still beats the lead.
	if winning, ok := weakestWinning(view.YourHand, *leadCard); ok {
		return game.Action{Kind: game.PlayCard, Card: &winning}
	}

	// Cannot beat: play worst card.
	worst := worstCard(view.YourHand)
	return game.Action{Kind: game.PlayCard, Card: &worst}
}
