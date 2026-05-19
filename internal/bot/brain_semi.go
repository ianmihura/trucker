package bot

import (
	"trucker/internal/game"
	"trucker/internal/game/rules"
)

// SemiOptimalBrain evaluates the hand once per Decide call and applies a tiered
// decision table. No lookahead, no opponent modelling.
type SemiOptimalBrain struct{}

func NewSemiOptimalBrain() SemiOptimalBrain { return SemiOptimalBrain{} }

func (b SemiOptimalBrain) Decide(view BotView) game.Action {
	action := b.decide(view)
	if contains(view.ValidActions, action.Kind) {
		return action
	}
	return fallbackAction(view)
}

func (b SemiOptimalBrain) decide(view BotView) game.Action {
	// Use full hand strength instead of remaining cards only
	fullHS := fullHandStrength(view)
	// Assess current position in terms of tricks won/lost
	position := assessTrickPosition(view)

	switch view.StateID {
	case game.StateTrucoBetting:
		return b.decideTrucoBet(view, fullHS, position)
	case game.StateEnvidoBetting:
		return b.decideEnvidoBet(view)
	case game.StatePlaying:
		// For card play, remaining hand is more relevant
		remainingHS := handStrength(view.YourHand)
		return b.decidePlaying(view, remainingHS)
	}

	return fallbackAction(view)
}

func (b SemiOptimalBrain) decideTrucoBet(view BotView, fullHandStrength float64, position TrickPosition) game.Action {
	hasRaise := contains(view.ValidActions, game.Raise)
	hasCall := contains(view.ValidActions, game.Call)
	hasCheck := contains(view.ValidActions, game.Check)
	hasFold := contains(view.ValidActions, game.Fold)

	maxBet := maxBetThisRound(view.Seats)
	
	// Get context-aware thresholds based on position
	callThreshold := getTrucoDecisionThreshold(position, view.Stage)
	raiseThreshold := callThreshold + 0.15 // Require stronger hand to raise

	if view.Stage == game.PreFlop {
		// Pre-flop decisions with position awareness
		if fullHandStrength > raiseThreshold && hasRaise {
			amount := view.BB * 2
			if amount <= maxBet {
				amount = maxBet + view.BB
			}
			return game.Action{Kind: game.Raise, Amount: amount}
		}
		if fullHandStrength > callThreshold {
			if hasCall {
				return game.Action{Kind: game.Call}
			}
			if hasCheck {
				return game.Action{Kind: game.Check}
			}
		}
		// Only fold if below threshold
		if hasFold {
			return game.Action{Kind: game.Fold}
		}
	} else {
		// Mid-hand truco betting with enhanced position awareness
		if fullHandStrength > raiseThreshold && hasRaise {
			// Be more aggressive when ahead
			amount := view.BB * 3
			if position.Status == Dominant || position.Status == AlreadyWon {
				amount = view.BB * 4 // Extra aggressive when winning
			}
			if amount <= maxBet {
				amount = maxBet + view.BB
			}
			return game.Action{Kind: game.Raise, Amount: amount}
		}
		
		if fullHandStrength > callThreshold {
			if hasCall {
				return game.Action{Kind: game.Call}
			}
			if hasCheck {
				return game.Action{Kind: game.Check}
			}
		}
		
		// Much more conservative folding - especially when ahead
		if position.Status == AlreadyWon || position.Status == Dominant {
			// Almost never fold when winning - prefer check
			if hasCheck {
				return game.Action{Kind: game.Check}
			}
		}
		
		// Only fold if facing raise and truly weak position
		if hasCall && hasFold && fullHandStrength < callThreshold {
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

func (b SemiOptimalBrain) decideEnvidoBet(view BotView) game.Action {
	// Defensive: if Announce ever appears (future state), announce true score.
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
	if hasFold {
		return game.Action{Kind: game.Fold}
	}

	return fallbackAction(view)
}

func (b SemiOptimalBrain) decidePlaying(view BotView, hs float64) game.Action {
	// Raise truco if hand is strong enough.
	if contains(view.ValidActions, game.RaiseTruco) && hs > 0.7 {
		return game.Action{Kind: game.RaiseTruco, Amount: view.BB * 2}
	}

	if contains(view.ValidActions, game.RaiseEnvido) && rules.Score(getFullHand(view), nil) >= 20 {
		return game.Action{Kind: game.RaiseEnvido, Amount: view.BB}
	}

	if !contains(view.ValidActions, game.PlayCard) || len(view.YourHand) == 0 {
		return fallbackAction(view)
	}

	// Determine trick index: PreFlop=0, Hand1=0 (trick 0), Hand2=1, Hand3=2.
	trickIdx := max(int(view.Stage)-1, 0)

	// Find a card played in the current trick by an opponent.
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
		// Leading: play best card.
		best := bestCard(view.YourHand)
		return game.Action{Kind: game.PlayCard, Card: &best}
	}

	// Responding: play weakest winning card if possible.
	if winning, ok := weakestWinning(view.YourHand, *leadCard); ok {
		return game.Action{Kind: game.PlayCard, Card: &winning}
	}

	// Cannot beat: save strong cards, play worst.
	worst := worstCard(view.YourHand)
	return game.Action{Kind: game.PlayCard, Card: &worst}
}

// cardStrength returns a [0,1] score for a single card using the truco hierarchy.
// 1.0 = ancho de espada (power 14 in base hierarchy), 0.0 = weakest card.
func cardStrength(c game.Card) float64 {
	const maxPower = 19.0 // {2,'p'} has power 19
	return float64(rules.TRUCO[c]) / maxPower
}

func handStrength(hand []game.Card) float64 {
	if len(hand) == 0 {
		return 0
	}
	total := 0.0
	for _, c := range hand {
		total += cardStrength(c)
	}
	return total / float64(len(hand))
}

func bestCard(hand []game.Card) game.Card {
	best := hand[0]
	for _, c := range hand[1:] {
		if rules.Beats(c, best) {
			best = c
		}
	}
	return best
}

func worstCard(hand []game.Card) game.Card {
	worst := hand[0]
	for _, c := range hand[1:] {
		if rules.Beats(worst, c) {
			worst = c
		}
	}
	return worst
}

// weakestWinning returns the lowest-power card in hand that beats against.
func weakestWinning(hand []game.Card, against game.Card) (game.Card, bool) {
	var best *game.Card
	for _, c := range hand {
		cc := c
		if !rules.Beats(cc, against) {
			continue
		}
		if best == nil || rules.Beats(*best, cc) {
			best = &cc
		}
	}
	if best == nil {
		return game.Card{}, false
	}
	return *best, true
}

func contains(kinds []game.ActionKind, target game.ActionKind) bool {
	for _, k := range kinds {
		if k == target {
			return true
		}
	}
	return false
}

func maxBetThisRound(seats []SeatSummary) int {
	max := 0
	for _, s := range seats {
		if s.BetThisRound > max {
			max = s.BetThisRound
		}
	}
	return max
}

func fallbackAction(view BotView) game.Action {
	for _, k := range []game.ActionKind{game.Check, game.Call, game.Fold, game.PlayCard} {
		if contains(view.ValidActions, k) {
			switch k {
			case game.PlayCard:
				if len(view.YourHand) > 0 {
					c := view.YourHand[0]
					return game.Action{Kind: game.PlayCard, Card: &c}
				}
			default:
				return game.Action{Kind: k}
			}
		}
	}
	if len(view.ValidActions) > 0 {
		return game.Action{Kind: view.ValidActions[0]}
	}
	return game.Action{Kind: game.Check}
}
