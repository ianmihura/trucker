package bot

import (
	"trucker/internal/game"
	"trucker/internal/game/rules"
)

// BotView is the bot's permitted view of the game — exactly what the per-seat
// JSON snapshot exposes. The brain cannot see opponents' hands or the deck.
type BotView struct {
	YourSeat     game.Seat
	YourHand     []game.Card
	ValidActions []game.ActionKind
	Seats        []SeatSummary
	Pots         BotPots
	Stage        game.Stage
	StateID      game.StateID
	ActorSeat    game.OptSeat
	BB           int
	CurrentBet   int        // bet to match in the current betting round
	Muestra      *game.Card // nil until revealed; cards in the view are then marked as piezas
	WithMuestra  bool
	NoFlor       bool
	Aggression   float64 // multiplies how much every brain bluffs, calls and raises; 0 means 1
}

type SeatSummary struct {
	Seat         game.Seat
	Chips        int
	CardCount    int
	Played       []game.Card
	Folded       bool
	EnvidoFolded bool
	BetThisRound int
}

type BotPots struct {
	Main   int
	Envido int
}

// getFullHand reconstructs the bot's complete original hand for envido calculation
// This combines both played cards and remaining cards to ensure fair scoring
func getFullHand(view BotView) []game.Card {
	// Find the bot's own played cards
	var playedCards []game.Card
	for _, seat := range view.Seats {
		if seat.Seat == view.YourSeat {
			playedCards = seat.Played
			break
		}
	}

	// Reconstruct full hand: played + remaining
	fullHand := make([]game.Card, 0, len(playedCards)+len(view.YourHand))
	fullHand = append(fullHand, playedCards...)
	fullHand = append(fullHand, view.YourHand...)
	return fullHand
}

// bestOpponentCard returns the strongest card an active opponent has played
// in the current trick, or nil when the bot leads.
func bestOpponentCard(view BotView) *game.Card {
	trickIdx := trickIndex(view.Stage)
	var best *game.Card
	for _, s := range view.Seats {
		if s.Seat == view.YourSeat || s.Folded || len(s.Played) <= trickIdx {
			continue
		}
		c := s.Played[trickIdx]
		if best == nil || rules.Beats(c, *best) {
			best = &c
		}
	}
	return best
}

// Brain decides the next action given the bot's permitted view of the game.
// Decide must return an action whose Kind is in view.ValidActions.
// If it returns an invalid kind the room will send back an ERROR and the bot
// retries on the next snapshot — no crash.
type Brain interface {
	Decide(view BotView) game.Action
}

// decide runs the shared betting policy. play picks the card when the bot does not bet.
func decide(view BotView, s style, play func() game.Card) game.Action {
	if view.Aggression > 0 {
		s = s.times(view.Aggression)
	}
	action := fallbackAction(view)
	switch view.StateID {
	case game.StateTrucoBetting, game.StateEnvidoBetting:
		action = s.bet(view)
	case game.StatePlaying:
		if a, ok := s.open(view); ok {
			action = a
		} else if contains(view.ValidActions, game.PlayCard) && len(view.YourHand) > 0 {
			c := play()
			action = game.Action{Kind: game.PlayCard, Card: &c}
		}
	}
	if !contains(view.ValidActions, action.Kind) {
		return fallbackAction(view)
	}
	return action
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
	// PlayCard before Fold: during card play folding throws away the hand.
	for _, k := range []game.ActionKind{game.Check, game.Call, game.PlayCard, game.Fold} {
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
