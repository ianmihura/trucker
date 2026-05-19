package bot

import (
	"math/rand/v2"

	"trucker/internal/game"
	"trucker/internal/game/rules"
)

// BlufferBrain is identical to SemiOptimalBrain except it sometimes bluffs:
// when its hand is weak it acts as if it has a great hand — raising and calling
// instead of folding, and playing aggressively to represent strength.
type BlufferBrain struct{}

func NewBlufferBrain() BlufferBrain { return BlufferBrain{} }

func (b BlufferBrain) Decide(view BotView) game.Action {
	action := b.decide(view)
	if contains(view.ValidActions, action.Kind) {
		return action
	}
	return fallbackAction(view)
}

func (b BlufferBrain) decide(view BotView) game.Action {
	// Use full hand strength instead of remaining cards only
	fullHS := fullHandStrength(view)
	// Assess current position in terms of tricks won/lost  
	position := assessTrickPosition(view)
	bluff := rand.Float64() < 0.25

	switch view.StateID {
	case game.StateTrucoBetting:
		return b.decideTrucoBet(view, fullHS, position, bluff)
	case game.StateEnvidoBetting:
		return b.decideEnvidoBet(view, bluff)
	case game.StatePlaying:
		// For card play, remaining hand is more relevant
		remainingHS := handStrength(view.YourHand)
		return b.decidePlaying(view, remainingHS, bluff)
	}

	return fallbackAction(view)
}

func (b BlufferBrain) decideTrucoBet(view BotView, fullHandStrength float64, position TrickPosition, bluff bool) game.Action {
	hasRaise := contains(view.ValidActions, game.Raise)
	hasCall := contains(view.ValidActions, game.Call)
	hasCheck := contains(view.ValidActions, game.Check)
	hasFold := contains(view.ValidActions, game.Fold)

	maxBet := maxBetThisRound(view.Seats)
	
	// Get context-aware thresholds based on position
	callThreshold := getTrucoDecisionThreshold(position, view.Stage)
	raiseThreshold := callThreshold + 0.15 // Require stronger hand to raise

	if view.Stage == game.PreFlop {
		// Strong hand or bluff with raises
		if (fullHandStrength > raiseThreshold || bluff) && hasRaise {
			amount := view.BB * 2
			if amount <= maxBet {
				amount = maxBet + view.BB
			}
			if bluff {
				amount = maxBet + view.BB // More aggressive bluff raises
			}
			return game.Action{Kind: game.Raise, Amount: amount}
		}
		
		// Good hand or bluff with calls/checks
		if fullHandStrength > callThreshold || bluff {
			if hasCall {
				return game.Action{Kind: game.Call}
			}
			if hasCheck {
				return game.Action{Kind: game.Check}
			}
		}
		
		// Only fold if below threshold and not bluffing
		if hasFold {
			return game.Action{Kind: game.Fold}
		}
	} else {
		// Mid-hand truco betting with enhanced position awareness
		
		// Strong hand or bluff raises
		if (fullHandStrength > raiseThreshold || (bluff && fullHandStrength > 0.3)) && hasRaise {
			amount := view.BB * 3
			if position.Status == Dominant || position.Status == AlreadyWon {
				amount = view.BB * 4 // Extra aggressive when winning
			}
			if bluff {
				amount = maxBet + view.BB // Aggressive bluff
			}
			if amount <= maxBet {
				amount = maxBet + view.BB
			}
			return game.Action{Kind: game.Raise, Amount: amount}
		}
		
		// Good hand or bluff calls/checks
		if fullHandStrength > callThreshold || bluff {
			if hasCall {
				return game.Action{Kind: game.Call}
			}
			if hasCheck {
				return game.Action{Kind: game.Check}
			}
		}
		
		// Enhanced folding logic - much more conservative when ahead
		if position.Status == AlreadyWon || position.Status == Dominant {
			// Almost never fold when winning - prefer check
			if hasCheck {
				return game.Action{Kind: game.Check}
			}
			// If must call/fold and winning, call unless extremely weak
			if hasCall && fullHandStrength > 0.15 && !bluff { // Very low threshold when ahead
				return game.Action{Kind: game.Call}
			}
		}
		
		// Standard folding for weak positions (but still consider bluffs)
		if hasCall && hasFold && fullHandStrength < callThreshold && !bluff {
			return game.Action{Kind: game.Fold}
		}
		if hasCheck {
			return game.Action{Kind: game.Check}
		}
		if hasFold {
			return game.Action{Kind: game.Fold}
		}
	}

	return fallbackAction(view)
}

func (b BlufferBrain) decideEnvidoBet(view BotView, bluff bool) game.Action {
	if contains(view.ValidActions, game.Announce) {
		fullHand := getFullHand(view)
		score := rules.Score(fullHand, nil)
		return game.Action{Kind: game.Announce, Score: score}
	}

	fullHand := getFullHand(view)
	envidoScore := rules.Score(fullHand, nil)
	hasRaise := contains(view.ValidActions, game.Raise)
	hasCall := contains(view.ValidActions, game.Call)
	hasCheck := contains(view.ValidActions, game.Check)
	hasFold := contains(view.ValidActions, game.Fold)

	ownChips := 0
	for _, s := range view.Seats {
		if s.Seat == view.YourSeat {
			ownChips = s.Chips
			break
		}
	}

	maxBet := maxBetThisRound(view.Seats)

	if envidoScore >= 27 && hasRaise {
		amount := maxBet + 10
		if amount > ownChips {
			amount = ownChips
		}
		if amount <= 0 {
			amount = 1
		}
		return game.Action{Kind: game.Raise, Amount: amount}
	}
	if envidoScore >= 20 {
		if hasCall {
			return game.Action{Kind: game.Call}
		}
		if hasCheck {
			return game.Action{Kind: game.Check}
		}
	}
	if bluff && hasRaise {
		amount := maxBet + 5
		if amount > ownChips {
			amount = ownChips
		}
		if amount <= 0 {
			amount = 1
		}
		return game.Action{Kind: game.Raise, Amount: amount}
	}
	if hasFold {
		return game.Action{Kind: game.Fold}
	}

	return fallbackAction(view)
}

func (b BlufferBrain) decidePlaying(view BotView, hs float64, bluff bool) game.Action {
	if contains(view.ValidActions, game.RaiseTruco) && (hs > 0.7 || (bluff && hs > 0.3)) {
		return game.Action{Kind: game.RaiseTruco, Amount: view.BB * 2}
	}

	envidoScore := rules.Score(getFullHand(view), nil)
	if contains(view.ValidActions, game.RaiseEnvido) && (envidoScore >= 20 || bluff) {
		return game.Action{Kind: game.RaiseEnvido, Amount: view.BB}
	}

	if !contains(view.ValidActions, game.PlayCard) || len(view.YourHand) == 0 {
		return fallbackAction(view)
	}

	trickIdx := max(int(view.Stage)-1, 0)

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
		if bluff {
			worst := worstCard(view.YourHand)
			return game.Action{Kind: game.PlayCard, Card: &worst}
		}
		best := bestCard(view.YourHand)
		return game.Action{Kind: game.PlayCard, Card: &best}
	}

	if winning, ok := weakestWinning(view.YourHand, *leadCard); ok {
		return game.Action{Kind: game.PlayCard, Card: &winning}
	}

	if bluff {
		best := bestCard(view.YourHand)
		return game.Action{Kind: game.PlayCard, Card: &best}
	}

	worst := worstCard(view.YourHand)
	return game.Action{Kind: game.PlayCard, Card: &worst}
}
