package rules

import (
	"testing"
	"trucker/internal/card"
)

func TestScore(t *testing.T) {
	tests := []struct {
		name string
		hand []card.Card
		want int
	}{
		{
			name: "same suit pair: 7+6 basto = 20+7+6=33",
			hand: []card.Card{
				{Suit: card.Basto, Rank: 7},
				{Suit: card.Basto, Rank: 6},
				{Suit: card.Espada, Rank: 3},
			},
			want: 33,
		},
		{
			name: "same suit pair: 1+2 espada = 20+1+2=23",
			hand: []card.Card{
				{Suit: card.Espada, Rank: 1},
				{Suit: card.Espada, Rank: 2},
				{Suit: card.Basto, Rank: 7},
			},
			want: 23,
		},
		{
			name: "no same-suit pair: highest single value=7",
			hand: []card.Card{
				{Suit: card.Espada, Rank: 7},
				{Suit: card.Basto, Rank: 3},
				{Suit: card.Oro, Rank: 2},
			},
			want: 7,
		},
		{
			name: "no pair, all face cards: score=0",
			hand: []card.Card{
				{Suit: card.Espada, Rank: 10},
				{Suit: card.Basto, Rank: 11},
				{Suit: card.Copa, Rank: 12},
			},
			want: 0,
		},
		{
			name: "pair with face card: 20+5+0=25",
			hand: []card.Card{
				{Suit: card.Copa, Rank: 5},
				{Suit: card.Copa, Rank: 12},
				{Suit: card.Oro, Rank: 1},
			},
			want: 25,
		},
		{
			name: "three same-suit: picks two best 6+5 = 20+6+5=31",
			hand: []card.Card{
				{Suit: card.Oro, Rank: 6},
				{Suit: card.Oro, Rank: 5},
				{Suit: card.Oro, Rank: 4},
			},
			want: 31,
		},
		{
			name: "exactly 33: 20+7+6 same suit",
			hand: []card.Card{
				{Suit: card.Copa, Rank: 7},
				{Suit: card.Copa, Rank: 6},
				{Suit: card.Basto, Rank: 1},
			},
			want: 33,
		},
		{
			name: "no pair, highest single = 1 (non-face)",
			hand: []card.Card{
				{Suit: card.Espada, Rank: 1},
				{Suit: card.Basto, Rank: 12},
				{Suit: card.Oro, Rank: 11},
			},
			want: 1,
		},
		{
			name: "two card hand same suit: 20+3+1=24",
			hand: []card.Card{
				{Suit: card.Copa, Rank: 3},
				{Suit: card.Copa, Rank: 1},
			},
			want: 24,
		},
		{
			name: "two card hand different suit: best single=3",
			hand: []card.Card{
				{Suit: card.Copa, Rank: 3},
				{Suit: card.Espada, Rank: 2},
			},
			want: 3,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Score(tt.hand, nil); got != tt.want {
				t.Errorf("Score() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestScore_ThreeSameSuit_PickBestTwo(t *testing.T) {
	// All three cards same suit; picks highest two values.
	hand := []card.Card{
		{Suit: card.Espada, Rank: 7},
		{Suit: card.Espada, Rank: 6},
		{Suit: card.Espada, Rank: 1},
	}
	// best two: 7+6 = 20+13 = 33
	if got := Score(hand, nil); got != 33 {
		t.Errorf("Score() = %d, want 33", got)
	}
}

func TestScore_MuestraIgnored(t *testing.T) {
	hand := []card.Card{
		{Suit: card.Espada, Rank: 7},
		{Suit: card.Basto, Rank: 3},
		{Suit: card.Oro, Rank: 2},
	}
	muestra := &card.Card{Suit: card.Basto, Rank: 3}
	// Muestra does not change envido scoring; same result as nil muestra.
	if Score(hand, muestra) != Score(hand, nil) {
		t.Error("muestra should not affect envido score")
	}
}

func TestScoreWithPlayedCards(t *testing.T) {
	// Test envido scoring with cards split between played and hand
	// This simulates the scenario where some cards were already played
	// but envido calculation should use the complete original hand
	
	tests := []struct {
		name         string
		playedCards  []card.Card
		remainingCards []card.Card
		expectedScore int
		description  string
	}{
		{
			name: "best envido split between played and remaining",
			playedCards: []card.Card{
				{Rank: 7, Suit: card.Oro},  // 7 of coins
				{Rank: 6, Suit: card.Oro},  // 6 of coins  
			},
			remainingCards: []card.Card{
				{Rank: 1, Suit: card.Espada}, // 1 of spades
			},
			expectedScore: 33, // 7+6+20 = 33 (best possible envido)
			description: "Should score 33 using the two oro cards (7+6+20)",
		},
		{
			name: "good envido with one played card",
			playedCards: []card.Card{
				{Rank: 5, Suit: card.Copa},  // 5 of cups
			},
			remainingCards: []card.Card{
				{Rank: 7, Suit: card.Copa},   // 7 of cups
				{Rank: 2, Suit: card.Espada}, // 2 of spades
			},
			expectedScore: 32, // 7+5+20 = 32
			description: "Should score 32 using the two copa cards (7+5+20)",
		},
		{
			name: "no suit pairs - best single card",
			playedCards: []card.Card{
				{Rank: 7, Suit: card.Oro},    // 7 of coins
				{Rank: 6, Suit: card.Copa},   // 6 of cups
			},
			remainingCards: []card.Card{
				{Rank: 5, Suit: card.Espada}, // 5 of spades
			},
			expectedScore: 7, // Best single card is 7
			description: "Should score 7 (best single card, no pairs)",
		},
		{
			name: "face cards don't contribute",
			playedCards: []card.Card{
				{Rank: 12, Suit: card.Oro},   // King of coins (0 points)
				{Rank: 7, Suit: card.Copa},   // 7 of cups
			},
			remainingCards: []card.Card{
				{Rank: 6, Suit: card.Copa},   // 6 of cups
			},
			expectedScore: 33, // 7+6+20 = 33 (king contributes 0)
			description: "Should score 33 using 7+6 copa (king contributes 0)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Combine all cards as would happen in the fixed implementation
			allCards := append(tt.playedCards, tt.remainingCards...)
			score := Score(allCards, nil)
			
			if score != tt.expectedScore {
				t.Errorf("Expected score %d, got %d. %s", tt.expectedScore, score, tt.description)
			}
			
			// Verify that scoring only remaining cards would be different (and wrong)
			// when there are envido-relevant played cards
			remainingOnlyScore := Score(tt.remainingCards, nil)
			if len(tt.playedCards) > 0 && hasEnvidoRelevantCards(tt.playedCards) {
				if remainingOnlyScore == score {
					t.Errorf("Scoring should differ when using only remaining cards vs all cards. "+
						"Got same score %d for both, which indicates the fix is needed", score)
				}
			}
		})
	}
}

// hasEnvidoRelevantCards checks if any of the cards would contribute to envido scoring
func hasEnvidoRelevantCards(cards []card.Card) bool {
	for _, c := range cards {
		if c.Rank < 10 { // Face cards (10, 11, 12) don't contribute
			return true
		}
	}
	return false
}
