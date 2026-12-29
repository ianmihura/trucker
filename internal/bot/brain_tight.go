package bot

import "trucker/internal/game"

// TightBrain is careful: it calls where others raise, and seldom bluffs.
type TightBrain struct{}

func NewTightBrain() TightBrain { return TightBrain{} }

func (b TightBrain) Decide(view BotView) game.Action {
	return decide(view, style{loose: 0.07, bluff: 0.02, edge: 1.65, noise: 0.15}, func() game.Card {
		return pickCard(view.YourHand, bestOpponentCard(view))
	})
}
