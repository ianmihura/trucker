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

// Brain decides the next action given the bot's permitted view of the game.
// Decide must return an action whose Kind is in view.ValidActions.
// If it returns an invalid kind the room will send back an ERROR and the bot
// retries on the next snapshot — no crash.
type Brain interface {
	Decide(view BotView) game.Action
}
