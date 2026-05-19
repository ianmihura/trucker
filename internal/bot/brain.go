package bot

import "trucker/internal/game"

// BotView is the bot's permitted view of the game — exactly what the per-seat
// JSON snapshot exposes. The brain cannot see opponents' hands or the deck.
type BotView struct {
	YourSeat     uint8
	YourHand     []game.Card
	ValidActions []game.ActionKind
	Seats        []SeatSummary
	Pots         BotPots
	Stage        game.Stage
	StateID      game.StateID
	ActorSeat    uint8
	BB           int
}

type SeatSummary struct {
	Seat         uint8
	Chips        int
	CardCount    int
	Played       []game.Card
	Folded       bool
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

// Brain decides the next action given the bot's permitted view of the game.
// Decide must return an action whose Kind is in view.ValidActions.
// If it returns an invalid kind the room will send back an ERROR and the bot
// retries on the next snapshot — no crash.
type Brain interface {
	Decide(view BotView) game.Action
}
