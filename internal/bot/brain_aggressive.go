package bot

import "trucker/internal/game"

// AggressiveBrain overrates its hand and reads it badly, so it raises and calls too much.
type AggressiveBrain struct{}

func NewAggressiveBrain() AggressiveBrain { return AggressiveBrain{} }

func (b AggressiveBrain) Decide(view BotView) game.Action {
	return decide(view, style{loose: 0.15, bluff: 0.20, edge: 1.4, noise: 0.35}, func() game.Card {
		return pickCard(view.YourHand, bestOpponentCard(view))
	})
}
