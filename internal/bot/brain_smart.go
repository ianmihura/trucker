package bot

import (
	"trucker/internal/game"
	"trucker/internal/game/rules"
)

// SmartBrain improves on SemiOptimalBrain with:
//   - Top-card vs mean-card separation so a single matador justifies aggression.
//   - Pot-odds calculation for call/fold decisions.
//   - Trick-context card-conservation strategy (lead worst when ahead).
//   - Flor-aware envido aggression.
//   - Stage-sensitive raise sizing.
type SmartBrain struct{}

func NewSmartBrain() SmartBrain { return SmartBrain{} }

func (b SmartBrain) Decide(view BotView) game.Action {
	action := b.decide(view)
	if contains(view.ValidActions, action.Kind) {
		return action
	}
	return fallbackAction(view)
}

func (b SmartBrain) decide(view BotView) game.Action {
	ev := evalHand(view)

	switch view.StateID {
	case game.StateTrucoBetting:
		return b.decideTrucoBet(view, ev)
	case game.StateEnvidoBetting:
		return b.decideEnvidoBet(view, ev)
	case game.StatePlaying:
		return b.decidePlaying(view, ev)
	}

	return fallbackAction(view)
}

// ── Truco Betting ────────────────────────────────────────────────────────────

func (b SmartBrain) decideTrucoBet(view BotView, ev handEval) game.Action {
	hasRaise := contains(view.ValidActions, game.Raise)
	hasCall := contains(view.ValidActions, game.Call)
	hasCheck := contains(view.ValidActions, game.Check)
	hasFold := contains(view.ValidActions, game.Fold)

	currentBet := maxBetThisRound(view.Seats)
	myBet := myBetThisRound(view.Seats, view.YourSeat)
	callAmount := currentBet - myBet
	totalPot := view.Pots.Main + callAmount // what the pot would be after calling

	if view.Stage == game.PreFlop {
		return b.decidePreFlopTruco(view, ev, callAmount, totalPot, hasRaise, hasCall, hasCheck, hasFold, currentBet)
	}
	return b.decideMidHandTruco(view, ev, callAmount, totalPot, hasCall, hasCheck, hasFold)
}

func (b SmartBrain) decidePreFlopTruco(
	view BotView, ev handEval,
	callAmount, totalPot int,
	hasRaise, hasCall, hasCheck, hasFold bool,
	currentBet int,
) game.Action {
	// Strong top card → raise with a 3× step.
	if ev.topPower > 0.84 && hasRaise {
		amount := currentBet + view.BB*3
		return game.Action{Kind: game.Raise, Amount: amount}
	}
	// Decent top card → raise by 1 BB.
	if ev.topPower > 0.65 && hasRaise {
		amount := currentBet + view.BB
		return game.Action{Kind: game.Raise, Amount: amount}
	}

	// Pot-odds-driven call: invest less than 30 % of the resulting pot → call.
	if callAmount > 0 {
		if potOdds(callAmount, totalPot) < 0.30 {
			if hasCall {
				return game.Action{Kind: game.Call}
			}
		}
	}

	// Mean strength sufficient → at least check/call.
	if ev.meanPower > 0.40 {
		if hasCall {
			return game.Action{Kind: game.Call}
		}
		if hasCheck {
			return game.Action{Kind: game.Check}
		}
	}

	if hasCheck {
		return game.Action{Kind: game.Check}
	}
	if hasFold {
		return game.Action{Kind: game.Fold}
	}
	return fallbackAction(view)
}

func (b SmartBrain) decideMidHandTruco(
	view BotView, ev handEval,
	callAmount, totalPot int,
	hasCall, hasCheck, hasFold bool,
) game.Action {
	// Use enhanced position assessment instead of basic tricksWon
	position := assessTrickPosition(view)
	
	// Context-aware threshold instead of fixed values
	threshold := getTrucoDecisionThreshold(position, view.Stage)

	// Pot odds calculation (keep existing logic)
	potOddsThreshold := 0.25
	if callAmount > 0 && potOdds(callAmount, totalPot) < potOddsThreshold {
		// Cheap pot defense
		if hasCall {
			return game.Action{Kind: game.Call}
		}
		if hasCheck {
			return game.Action{Kind: game.Check}
		}
	}

	// Main decision logic with dynamic threshold
	if ev.topPower > threshold {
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
		if hasCall && ev.topPower > 0.15 { // Very low threshold when ahead
			return game.Action{Kind: game.Call}
		}
	}

	// Standard folding logic for other positions
	if hasCall && hasFold && ev.topPower < threshold {
		return game.Action{Kind: game.Fold}
	}
	if hasCheck {
		return game.Action{Kind: game.Check}
	}
	if hasFold {
		return game.Action{Kind: game.Fold}
	}
	return fallbackAction(view)
}

// ── Envido Betting ───────────────────────────────────────────────────────────

func (b SmartBrain) decideEnvidoBet(view BotView, ev handEval) game.Action {
	if contains(view.ValidActions, game.Announce) {
		fullHand := getFullHand(view)
		score := rules.Score(fullHand, nil)
		return game.Action{Kind: game.Announce, Score: score}
	}

	hasRaise := contains(view.ValidActions, game.Raise)
	hasCall := contains(view.ValidActions, game.Call)
	hasCheck := contains(view.ValidActions, game.Check)
	hasFold := contains(view.ValidActions, game.Fold)

	myChips := myChips(view)
	currentBet := maxBetThisRound(view.Seats)
	myBet := myBetThisRound(view.Seats, view.YourSeat)
	callAmount := currentBet - myBet
	envidoPot := view.Pots.Envido + callAmount

	// Flor is unbeatable → always raise.
	if ev.hasFlor && hasRaise {
		amount := raiseAmount(currentBet, view.BB*2, myChips)
		return game.Action{Kind: game.Raise, Amount: amount}
	}

	// Very strong envido score → raise.
	if ev.envidoScore >= 29 && hasRaise {
		amount := raiseAmount(currentBet, max(view.BB, envidoPot/4), myChips)
		return game.Action{Kind: game.Raise, Amount: amount}
	}

	// Good envido: call if pot odds are acceptable.
	if ev.envidoScore >= 24 {
		if callAmount > 0 {
			if potOdds(callAmount, envidoPot) < 0.35 {
				if hasCall {
					return game.Action{Kind: game.Call}
				}
			}
		} else {
			if hasCheck {
				return game.Action{Kind: game.Check}
			}
		}
	}

	// Marginal envido: check for free, fold to any bet.
	if ev.envidoScore >= 20 {
		if hasCheck {
			return game.Action{Kind: game.Check}
		}
		if hasCall && callAmount == 0 {
			return game.Action{Kind: game.Call}
		}
	}

	if hasFold {
		return game.Action{Kind: game.Fold}
	}
	if hasCheck {
		return game.Action{Kind: game.Check}
	}
	return fallbackAction(view)
}

// ── Card Play ────────────────────────────────────────────────────────────────

func (b SmartBrain) decidePlaying(view BotView, ev handEval) game.Action {
	// Enhanced truco raising with position awareness
	position := assessTrickPosition(view)
	
	// Adjust raising threshold based on position
	raiseThreshold := 0.78
	if position.Status == Dominant || position.Status == AlreadyWon {
		raiseThreshold = 0.65 // More aggressive when ahead
	} else if position.Status == Disadvantaged {
		raiseThreshold = 0.85 // More conservative when behind
	}
	
	// Raise truco based on position and hand strength
	if contains(view.ValidActions, game.RaiseTruco) && ev.topPower > raiseThreshold {
		amount := view.BB * 2
		if position.Status == Dominant {
			amount = view.BB * 3 // More aggressive when ahead
		}
		return game.Action{Kind: game.RaiseTruco, Amount: amount}
	}

	if contains(view.ValidActions, game.RaiseEnvido) && ev.envidoScore >= 24 {
		return game.Action{Kind: game.RaiseEnvido, Amount: view.BB}
	}

	if !contains(view.ValidActions, game.PlayCard) || len(view.YourHand) == 0 {
		return fallbackAction(view)
	}

	trickIdx := trickIndex(view.Stage)
	mine, _ := tricksWon(view)

	// Find the card an active opponent already played in this trick.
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
		return b.decideLeading(view, ev, trickIdx, mine)
	}
	return b.decideResponding(view, leadCard)
}

// decideLeading chooses which card to play when we act first in the trick.
//   - Trick 0: lead best (apply early pressure).
//   - Trick 1 and we already won trick 0: lead worst (deceive / conserve power).
//   - Otherwise: lead best.
func (b SmartBrain) decideLeading(view BotView, _ handEval, trickIdx, mine int) game.Action {
	var card game.Card
	if trickIdx == 1 && mine >= 1 {
		// Ahead: disguise strength, dump worst.
		card = worstCard(view.YourHand)
	} else {
		card = bestCard(view.YourHand)
	}
	return game.Action{Kind: game.PlayCard, Card: &card}
}

// decideResponding chooses which card to play when responding to an opponent's card.
func (b SmartBrain) decideResponding(view BotView, leadCard *game.Card) game.Action {
	// Play the weakest card that still wins — conserve power.
	if winning, ok := weakestWinning(view.YourHand, *leadCard); ok {
		return game.Action{Kind: game.PlayCard, Card: &winning}
	}
	// Cannot beat: dump weakest card to save power for later tricks.
	worst := worstCard(view.YourHand)
	return game.Action{Kind: game.PlayCard, Card: &worst}
}

// ── Hand Evaluation ──────────────────────────────────────────────────────────

// handEval is a richer hand assessment than a single float.
type handEval struct {
	topPower       float64 // normalised power [0,1] of the best card in complete original hand
	meanPower      float64 // normalised mean power of complete original hand
	remainingPower float64 // normalised power [0,1] of best card remaining in hand
	envidoScore    int
	hasFlor        bool
}

const maxTrucoPower = 19.0 // {2,'p'} has the highest power (19)

// evalHand computes a handEval from the bot's visible hand.
func evalHand(view BotView) handEval {
	// Use complete original hand for ALL calculations, not just envido
	fullHand := getFullHand(view)
	remainingHand := view.YourHand
	
	if len(fullHand) == 0 {
		return handEval{}
	}

	// Calculate power stats from COMPLETE hand
	fullTop := uint8(0)
	fullSum := 0.0
	for _, c := range fullHand {
		p := rules.TRUCO[c]
		if p > fullTop {
			fullTop = p
		}
		fullSum += float64(p)
	}
	
	// Also track remaining hand power for card play decisions
	remainingTop := uint8(0)
	remainingSum := 0.0
	for _, c := range remainingHand {
		p := rules.TRUCO[c]
		if p > remainingTop {
			remainingTop = p
		}
		remainingSum += float64(p)
	}
	
	ev := handEval{
		topPower:      float64(fullTop) / maxTrucoPower,     // ✅ Full hand top
		meanPower:     fullSum / (float64(len(fullHand)) * maxTrucoPower),  // ✅ Full hand mean
		remainingPower: float64(remainingTop) / maxTrucoPower,  // New: remaining hand context
		envidoScore:   rules.Score(fullHand, nil),              // ✅ Already correct
		hasFlor:       rules.HasFlor(fullHand, nil),            // ✅ Already correct
	}
	return ev
}

// ── Trick tracking ───────────────────────────────────────────────────────────

// tricksWon returns the number of completed tricks won by us and by our best
// opponent respectively. It infers winners by comparing card powers from the
// Played slices in the BotView — no hidden information required.
//
// A trick is considered complete when at least one opponent has a card at that
// trick index AND we also have a card there (both have played into it).
func tricksWon(view BotView) (mine, theirs int) {
	mySeat := view.YourSeat

	// Collect our played cards.
	var myPlayed []game.Card
	for _, s := range view.Seats {
		if s.Seat == mySeat {
			myPlayed = s.Played
			break
		}
	}

	for trickIdx := range myPlayed {
		myCard := myPlayed[trickIdx]

		// Find the best opponent card in this trick.
		bestOppPower := uint8(0)
		anyOpp := false
		for _, s := range view.Seats {
			if s.Seat == mySeat || s.Folded {
				continue
			}
			if len(s.Played) <= trickIdx {
				continue
			}
			p := rules.TRUCO[s.Played[trickIdx]]
			anyOpp = true
			if p > bestOppPower {
				bestOppPower = p
			}
		}

		if !anyOpp {
			continue // trick not yet complete from opponents' side
		}

		myPower := rules.TRUCO[myCard]
		if myPower > bestOppPower {
			mine++
		} else if bestOppPower > myPower {
			theirs++
		}
		// Ties (parda) count for neither.
	}
	return
}

// ── Utility helpers ──────────────────────────────────────────────────────────

// potOdds returns the fraction of the resulting pot that the call costs.
// A ratio below ~0.25 is almost always profitable to call; above 0.50 requires
// strong equity. Returns 0 when totalPot is 0 (treat as free).
func potOdds(callAmount, totalPot int) float64 {
	if totalPot <= 0 {
		return 0
	}
	return float64(callAmount) / float64(totalPot)
}

// raiseAmount computes a raise total: current floor + step, capped at chips.
// Ensures the result is at least currentBet+1 so it is always a legal raise.
func raiseAmount(currentBet, step, chips int) int {
	amount := currentBet + max(step, 1)
	if amount > chips {
		amount = chips
	}
	if amount <= currentBet {
		amount = currentBet + 1
	}
	return amount
}

// myBetThisRound returns our own BetThisRound from the seat summaries.
func myBetThisRound(seats []SeatSummary, mySeat uint8) int {
	for _, s := range seats {
		if s.Seat == mySeat {
			return s.BetThisRound
		}
	}
	return 0
}

// myChips returns our chip count from the seat summaries.
func myChips(view BotView) int {
	for _, s := range view.Seats {
		if s.Seat == view.YourSeat {
			return s.Chips
		}
	}
	return 0
}

// trickIndex maps Stage to the 0-based trick array index.
func trickIndex(stage game.Stage) int {
	switch stage {
	case game.Hand2:
		return 1
	case game.Hand3:
		return 2
	default:
		return 0 // PreFlop and Hand1 both use trick 0
	}
}
