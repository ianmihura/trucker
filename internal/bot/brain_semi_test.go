package bot

import (
	"testing"

	"trucker/internal/game"
)

// strongHand returns 3 high-power cards with mean strength > 0.9.
// Powers: 14+13+12 = 39; mean = 39/(3*14) ≈ 0.929.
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

// Test the new full hand strength calculation vs old method
func TestFullHandStrengthVsRemainingHand(t *testing.T) {
	// Create a view where bot has played strong cards but has weak remaining cards
	view := BotView{
		YourSeat: 0,
		YourHand: []game.Card{
			{Rank: 4, Suit: game.Copa}, // Weak remaining card (4 of cups)
		},
		Seats: []SeatSummary{
			{
				Seat: 0,
				Played: []game.Card{
					{Rank: 1, Suit: game.Espada}, // Ace of Spades (very strong)
					{Rank: 7, Suit: game.Oro},    // 7 of Coins (strong)
				},
			},
		},
	}

	fullHS := fullHandStrength(view)
	remainingHS := handStrength(view.YourHand)

	// Full hand strength should be much higher than remaining hand strength
	if fullHS <= remainingHS {
		t.Errorf("Full hand strength (%f) should be greater than remaining hand strength (%f)", fullHS, remainingHS)
	}

	// Full hand should be stronger than remaining hand due to strong played cards
	if fullHS < 0.4 {
		t.Errorf("Full hand strength should be decent due to strong played cards, got %f", fullHS)
	}

	// Remaining hand should be weak
	if remainingHS > 0.6 {
		t.Errorf("Remaining hand strength should be low due to weak card, got %f", remainingHS)
	}
}

// Test position assessment in various game states
func TestAssessTrickPosition(t *testing.T) {
	tests := []struct {
		name         string
		myPlayed     []game.Card
		oppPlayed    []game.Card
		expectedStatus GameStatus
		description  string
	}{
		{
			name:         "winning 1-0",
			myPlayed:     []game.Card{{Rank: 1, Suit: game.Espada}}, // Strong card
			oppPlayed:    []game.Card{{Rank: 3, Suit: game.Basto}},  // Weak card
			expectedStatus: Dominant,
			description:  "Should be Dominant when ahead 1-0",
		},
		{
			name:         "losing 0-1", 
			myPlayed:     []game.Card{{Rank: 3, Suit: game.Basto}},  // Weak card
			oppPlayed:    []game.Card{{Rank: 1, Suit: game.Espada}}, // Strong card
			expectedStatus: Disadvantaged,
			description:  "Should be Disadvantaged when behind 0-1",
		},
		{
			name:         "tied 1-1",
			myPlayed:     []game.Card{{Rank: 1, Suit: game.Espada}, {Rank: 3, Suit: game.Basto}}, // Win, lose
			oppPlayed:    []game.Card{{Rank: 2, Suit: game.Basto}, {Rank: 7, Suit: game.Oro}},    // Lose, win
			expectedStatus: Competitive,
			description:  "Should be Competitive when tied 1-1",
		},
		{
			name:         "already won 2-0",
			myPlayed:     []game.Card{{Rank: 1, Suit: game.Espada}, {Rank: 7, Suit: game.Oro}}, // Two strong cards
			oppPlayed:    []game.Card{{Rank: 3, Suit: game.Basto}, {Rank: 4, Suit: game.Copa}}, // Two weak cards
			expectedStatus: AlreadyWon,
			description:  "Should be AlreadyWon when ahead 2-0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			view := BotView{
				YourSeat: 0,
				YourHand: []game.Card{{Rank: 5, Suit: game.Copa}}, // Some remaining card
				Seats: []SeatSummary{
					{
						Seat:   0,
						Played: tt.myPlayed,
					},
					{
						Seat:   1, 
						Played: tt.oppPlayed,
					},
				},
			}

			position := assessTrickPosition(view)
			
			if position.Status != tt.expectedStatus {
				t.Errorf("%s: expected status %v, got %v", tt.description, tt.expectedStatus, position.Status)
			}
		})
	}
}

// Test that bots don't fold inappropriately when winning  
func TestBotDoesNotFoldWhenWinning(t *testing.T) {
	// Setup: Bot has won 1 trick (1-0 ahead), has decent remaining cards
	view := BotView{
		YourSeat: 0,
		YourHand: []game.Card{
			{Rank: 6, Suit: game.Copa},  // Decent card
			{Rank: 4, Suit: game.Oro},   // Mediocre card
		},
		Seats: []SeatSummary{
			{
				Seat: 0,
				Played: []game.Card{
					{Rank: 1, Suit: game.Espada}, // Won with Ace of Spades
				},
			},
			{
				Seat: 1,
				Played: []game.Card{
					{Rank: 3, Suit: game.Basto}, // Opponent played weak card
				},
			},
		},
		Stage: game.Hand2, // Mid-hand
		ValidActions: []game.ActionKind{game.Call, game.Fold},
		BB: 10,
	}

	brain := NewSemiOptimalBrain()
	action := brain.Decide(view)

	// Bot should NOT fold when ahead 1-0
	if action.Kind == game.Fold {
		t.Error("Bot should not fold when ahead 1-0 with decent cards")
	}

	// Should prefer to call when ahead
	if action.Kind != game.Call {
		t.Errorf("Bot should call when ahead 1-0, got %v", action.Kind)
	}
}

// Test context-aware decision thresholds
func TestGetTrucoDecisionThreshold(t *testing.T) {
	tests := []struct {
		position      TrickPosition
		stage         game.Stage
		expectedRange [2]float64 // [min, max] expected threshold range
		description   string
	}{
		{
			position:      TrickPosition{Status: AlreadyWon},
			stage:         game.Hand2,
			expectedRange: [2]float64{0.0, 0.1},
			description:   "Should have very low threshold when already won",
		},
		{
			position:      TrickPosition{Status: Dominant},
			stage:         game.Hand2,
			expectedRange: [2]float64{0.2, 0.3},
			description:   "Should have low threshold when dominant (1-0)",
		},
		{
			position:      TrickPosition{Status: Disadvantaged},
			stage:         game.Hand2,
			expectedRange: [2]float64{0.6, 0.7},
			description:   "Should have high threshold when disadvantaged (0-1)",
		},
		{
			position:      TrickPosition{Status: Desperate},
			stage:         game.Hand2,
			expectedRange: [2]float64{0.7, 0.8},
			description:   "Should have very high threshold when desperate",
		},
	}

	for _, tt := range tests {
		t.Run(tt.description, func(t *testing.T) {
			threshold := getTrucoDecisionThreshold(tt.position, tt.stage)
			
			if threshold < tt.expectedRange[0] || threshold > tt.expectedRange[1] {
				t.Errorf("Threshold %f outside expected range [%f, %f] for %s", 
					threshold, tt.expectedRange[0], tt.expectedRange[1], tt.description)
			}
		})
	}
}

// Test that SmartBrain's evalHand now uses full hand for power calculations
func TestSmartBrainEvalHandUsesFullHand(t *testing.T) {
	view := BotView{
		YourSeat: 0,
		YourHand: []game.Card{
			{Rank: 3, Suit: game.Basto}, // Weak remaining card
		},
		Seats: []SeatSummary{
			{
				Seat: 0,
				Played: []game.Card{
					{Rank: 1, Suit: game.Espada}, // Ace of Spades (very strong)
				},
			},
		},
	}

	ev := evalHand(view)

	// topPower should reflect the Ace of Spades, not the weak remaining card
	if ev.topPower < 0.7 { // Ace should give high top power
		t.Errorf("Top power should reflect strong played cards, got %f", ev.topPower)
	}

	// meanPower should be reasonable considering all cards
	if ev.meanPower < 0.4 {
		t.Errorf("Mean power should consider all cards including played ones, got %f", ev.meanPower)
	}

	// Should have remaining power tracking too
	if ev.remainingPower > ev.topPower {
		t.Error("Remaining power should be less than full hand top power in this scenario")
	}
}

func TestBrainsRaiseTrucoMidHand(t *testing.T) {
	brains := map[string]Brain{"semi": NewSemiOptimalBrain(), "smart": NewSmartBrain()}
	hands := map[game.Stage][]game.Card{
		game.Hand1: strongHand(),
		game.Hand2: strongHand()[:2],
		game.Hand3: strongHand()[2:],
	}
	for name, brain := range brains {
		for stage, hand := range hands {
			view := BotView{
				YourHand:     hand,
				ValidActions: []game.ActionKind{game.PlayCard, game.Fold, game.RaiseTruco},
				Seats:        seatsFor(hand, 0),
				Stage:        stage,
				StateID:      game.StatePlaying,
				BB:           20,
			}
			if got := brain.Decide(view); got.Kind != game.RaiseTruco {
				t.Errorf("%s at %v: want RaiseTruco, got %v", name, stage, got.Kind)
			}
		}
	}
}
