package bot

import (
	"testing"

	"trucker/internal/game"
)

// strongHand returns 3 high-power cards with mean strength > 0.65.
// Powers: 14+13+12 = 39; mean = 39/(3*19) ≈ 0.684.
func strongHand() []game.Card {
	return []game.Card{
		{Rank: 1, Suit: game.Espada}, // ancho de espada: power 14
		{Rank: 1, Suit: game.Basto},  // ancho de basto: power 13
		{Rank: 7, Suit: game.Espada}, // siete de espada: power 12
	}
}

// weakHand returns 3 low-power cards.
func weakHand() []game.Card {
	return []game.Card{
		{Rank: 4, Suit: game.Copa},   // power 1
		{Rank: 5, Suit: game.Basto},  // power 2
		{Rank: 6, Suit: game.Oro},    // power 3
	}
}

// highEnvidoHand returns cards with envido score >= 27.
func highEnvidoHand() []game.Card {
	return []game.Card{
		{Rank: 7, Suit: game.Espada}, // espada
		{Rank: 6, Suit: game.Espada}, // espada — envido = 20+7+6 = 33
		{Rank: 4, Suit: game.Copa},
	}
}

// lowEnvidoHand returns cards with envido score < 20.
func lowEnvidoHand() []game.Card {
	return []game.Card{
		{Rank: 1, Suit: game.Espada},
		{Rank: 1, Suit: game.Copa},
		{Rank: 1, Suit: game.Basto},
	}
}

func seatsFor(hand []game.Card, yourSeat uint8) []SeatSummary {
	return []SeatSummary{
		{Seat: yourSeat, Chips: 1000},
		{Seat: 1 - yourSeat, Chips: 1000, CardCount: 3},
	}
}

func TestSemiOptimal_StrongHandRaise(t *testing.T) {
	brain := NewSemiOptimalBrain()
	view := BotView{
		YourSeat:     0,
		YourHand:     strongHand(),
		ValidActions: []game.ActionKind{game.Fold, game.Call, game.Raise},
		Seats:        seatsFor(strongHand(), 0),
		Stage:        game.PreFlop,
		StateID:      game.StateTrucoBetting,
		ActorSeat:    0,
		BB:           20,
		Pots:         BotPots{Main: 30},
	}

	action := brain.Decide(view)
	if action.Kind != game.Raise {
		t.Errorf("strong hand in TrucoBetting PreFlop: want Raise, got %v", action.Kind)
	}
}

func TestSemiOptimal_WeakHandFacingRaiseFold(t *testing.T) {
	brain := NewSemiOptimalBrain()
	view := BotView{
		YourSeat:     0,
		YourHand:     weakHand(),
		ValidActions: []game.ActionKind{game.Fold, game.Call, game.Raise},
		Seats: []SeatSummary{
			{Seat: 0, Chips: 1000, BetThisRound: 20},
			{Seat: 1, Chips: 1000, BetThisRound: 40}, // opponent raised
		},
		Stage:     game.Hand1,
		StateID:   game.StateTrucoBetting,
		ActorSeat: 0,
		BB:        20,
		Pots:      BotPots{Main: 60},
	}

	action := brain.Decide(view)
	if action.Kind != game.Fold {
		t.Errorf("weak hand mid-hand facing raise: want Fold, got %v", action.Kind)
	}
}

func TestSemiOptimal_HighEnvidoRaise(t *testing.T) {
	brain := NewSemiOptimalBrain()
	view := BotView{
		YourSeat:     0,
		YourHand:     highEnvidoHand(),
		ValidActions: []game.ActionKind{game.Fold, game.Call, game.Raise},
		Seats:        seatsFor(highEnvidoHand(), 0),
		Stage:        game.PreFlop,
		StateID:      game.StateEnvidoBetting,
		ActorSeat:    0,
		BB:           20,
		Pots:         BotPots{Envido: 20},
	}

	action := brain.Decide(view)
	if action.Kind != game.Raise {
		t.Errorf("high envido score: want Raise, got %v", action.Kind)
	}
}

func TestSemiOptimal_LowEnvidoFold(t *testing.T) {
	brain := NewSemiOptimalBrain()
	view := BotView{
		YourSeat:     0,
		YourHand:     lowEnvidoHand(),
		ValidActions: []game.ActionKind{game.Fold, game.Call},
		Seats:        seatsFor(lowEnvidoHand(), 0),
		Stage:        game.PreFlop,
		StateID:      game.StateEnvidoBetting,
		ActorSeat:    0,
		BB:           20,
		Pots:         BotPots{Envido: 20},
	}

	action := brain.Decide(view)
	if action.Kind != game.Fold {
		t.Errorf("low envido score: want Fold, got %v", action.Kind)
	}
}

func TestSemiOptimal_PlayingLeadingBestCard(t *testing.T) {
	brain := NewSemiOptimalBrain()
	hand := []game.Card{
		{Rank: 1, Suit: game.Espada}, // power 14 — best
		{Rank: 4, Suit: game.Copa},   // power 1 — worst
		{Rank: 3, Suit: game.Basto},  // power 10
	}
	view := BotView{
		YourSeat:     0,
		YourHand:     hand,
		ValidActions: []game.ActionKind{game.PlayCard, game.Fold, game.RaiseTruco},
		Seats: []SeatSummary{
			{Seat: 0, Chips: 1000},
			{Seat: 1, Chips: 1000, CardCount: 3}, // opponent hasn't played yet
		},
		Stage:     game.Hand1,
		StateID:   game.StatePlaying,
		ActorSeat: 0,
		BB:        20,
	}

	action := brain.Decide(view)
	if action.Kind != game.PlayCard {
		t.Fatalf("want PlayCard, got %v", action.Kind)
	}
	want := game.Card{Rank: 1, Suit: game.Espada}
	if *action.Card != want {
		t.Errorf("leading: want best card %v, got %v", want, *action.Card)
	}
}

func TestSemiOptimal_PlayingLosingTrickWorstCard(t *testing.T) {
	brain := NewSemiOptimalBrain()
	// Opponent has played ancho de espada (power 14) — nothing beats it.
	hand := []game.Card{
		{Rank: 3, Suit: game.Basto}, // power 10
		{Rank: 4, Suit: game.Copa},  // power 1 — worst
	}
	view := BotView{
		YourSeat:     0,
		YourHand:     hand,
		ValidActions: []game.ActionKind{game.PlayCard, game.Fold, game.RaiseTruco},
		Seats: []SeatSummary{
			{Seat: 0, Chips: 1000},
			{
				Seat:     1,
				Chips:    1000,
				CardCount: 2,
				Played:   []game.Card{{Rank: 1, Suit: game.Espada}}, // trick 0 card
			},
		},
		Stage:     game.Hand1,
		StateID:   game.StatePlaying,
		ActorSeat: 0,
		BB:        20,
	}

	action := brain.Decide(view)
	if action.Kind != game.PlayCard {
		t.Fatalf("want PlayCard, got %v", action.Kind)
	}
	want := game.Card{Rank: 4, Suit: game.Copa} // worst card preserved strong card
	if *action.Card != want {
		t.Errorf("losing trick: want worst card %v, got %v", want, *action.Card)
	}
}

func TestSemiOptimal_AlwaysValidAction(t *testing.T) {
	brain := NewSemiOptimalBrain()

	// All combinations of ValidActions the game might present.
	actionSets := [][]game.ActionKind{
		{game.PlayCard, game.Fold, game.RaiseTruco},
		{game.Fold, game.Call, game.Raise},
		{game.Fold, game.Check},
		{game.Fold, game.Call},
		{game.Fold, game.Check, game.Raise},
	}

	hands := [][]game.Card{
		strongHand(),
		weakHand(),
		highEnvidoHand(),
		lowEnvidoHand(),
	}

	states := []game.StateID{
		game.StatePlaying,
		game.StateTrucoBetting,
		game.StateEnvidoBetting,
	}

	stages := []game.Stage{game.PreFlop, game.Hand1, game.Hand2, game.Hand3}

	for _, as := range actionSets {
		for _, hand := range hands {
			for _, stateID := range states {
				for _, stage := range stages {
					view := BotView{
						YourSeat:     0,
						YourHand:     hand,
						ValidActions: as,
						Seats:        seatsFor(hand, 0),
						Stage:        stage,
						StateID:      stateID,
						ActorSeat:    0,
						BB:           20,
						Pots:         BotPots{Main: 40, Envido: 10},
					}
					action := brain.Decide(view)
					if !contains(as, action.Kind) {
						t.Errorf("Decide returned invalid action %v (valid: %v) state=%v stage=%v",
							action.Kind, as, stateID, stage)
					}
				}
			}
		}
	}
}
