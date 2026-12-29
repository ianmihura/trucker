package bot

import (
	"math/rand/v2"

	"trucker/internal/game"
)

// BlufferBrain bets sound hands like the others, but often represents a strong
// hand it does not have. Now and then it also leads its worst card.
type BlufferBrain struct{}

func NewBlufferBrain() BlufferBrain { return BlufferBrain{} }

func (b BlufferBrain) Decide(view BotView) game.Action {
	return decide(view, style{loose: 0.10, bluff: 0.20, edge: 1.75, noise: 0.25}, func() game.Card {
		top := bestOpponentCard(view)
		if top == nil && rand.Float64() < 0.25 {
			return worstCard(view.YourHand)
		}
		return pickCard(view.YourHand, top)
	})
}
