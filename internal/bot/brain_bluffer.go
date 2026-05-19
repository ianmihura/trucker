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
	hs := handStrength(view.YourHand)
	bluff := rand.Float64() < 0.25

	switch view.StateID {
	case game.StateTrucoBetting:
		return b.decideTrucoBet(view, hs, bluff)
	case game.StateEnvidoBetting:
		return b.decideEnvidoBet(view, bluff)
	case game.StatePlaying:
		return b.decidePlaying(view, hs, bluff)
	}

	return fallbackAction(view)
}

func (b BlufferBrain) decideTrucoBet(view BotView, hs float64, bluff bool) game.Action {
	hasRaise := contains(view.ValidActions, game.Raise)
	hasCall := contains(view.ValidActions, game.Call)
	hasCheck := contains(view.ValidActions, game.Check)
	hasFold := contains(view.ValidActions, game.Fold)

	maxBet := maxBetThisRound(view.Seats)

	if view.Stage == game.PreFlop {
		if hs > 0.65 && hasRaise {
			amount := view.BB * 2
			if amount <= maxBet {
				amount = maxBet + view.BB
			}
			return game.Action{Kind: game.Raise, Amount: amount}
		}
		if hs > 0.35 {
			if hasCall {
				return game.Action{Kind: game.Call}
			}
			if hasCheck {
				return game.Action{Kind: game.Check}
			}
		}
		if bluff {
			if hasRaise {
				amount := maxBet + view.BB
				return game.Action{Kind: game.Raise, Amount: amount}
			}
			if hasCall {
				return game.Action{Kind: game.Call}
			}
			if hasCheck {
				return game.Action{Kind: game.Check}
			}
		}
		if hasFold {
			return game.Action{Kind: game.Fold}
		}
	} else {
		if hs > 0.5 {
			if hasCall {
				return game.Action{Kind: game.Call}
			}
			if hasCheck {
				return game.Action{Kind: game.Check}
			}
		}
		if bluff && hs <= 0.5 {
			if hasCall {
				return game.Action{Kind: game.Call}
			}
			if hasCheck {
				return game.Action{Kind: game.Check}
			}
			if hasRaise {
				return game.Action{Kind: game.Raise, Amount: maxBet + view.BB}
			}
		}
		if hasCall && hasFold {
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
