package bot

import (
	"trucker/internal/game"
	"trucker/internal/game/rules"
)

// SharpBrain reads its hand right and bluffs a little. After winning the first
// trick it leads its worst card, to save the good one for the last.
type SharpBrain struct{}

func NewSharpBrain() SharpBrain { return SharpBrain{} }

func (b SharpBrain) Decide(view BotView) game.Action {
	return decide(view, style{loose: 0.15, bluff: 0.10, edge: 1.55}, func() game.Card {
		top := bestOpponentCard(view)
		if top == nil && view.Stage == game.Hand2 && wonFirstTrick(view) {
			return worstCard(view.YourHand)
		}
		return pickCard(view.YourHand, top)
	})
}

func wonFirstTrick(view BotView) bool {
	var mine, best game.Card
	for _, s := range view.Seats {
		if len(s.Played) == 0 {
			continue
		}
		if s.Seat == view.YourSeat {
			mine = s.Played[0]
		} else if !s.Folded && rules.Beats(s.Played[0], best) {
			best = s.Played[0]
		}
	}
	return rules.Beats(mine, best)
}
