package rules

import (
	"testing"
	"trucker/internal/card"
)

func TestHasFlor(t *testing.T) {
	tests := []struct {
		name string
		hand []card.Card
		want bool
	}{
		{
			name: "three espada = flor",
			hand: []card.Card{
				{Suit: card.Espada, Rank: 1},
				{Suit: card.Espada, Rank: 3},
				{Suit: card.Espada, Rank: 7},
			},
			want: true,
		},
		{
			name: "three basto = flor",
			hand: []card.Card{
				{Suit: card.Basto, Rank: 2},
				{Suit: card.Basto, Rank: 5},
				{Suit: card.Basto, Rank: 12},
			},
			want: true,
		},
		{
			name: "mixed suits = no flor",
			hand: []card.Card{
				{Suit: card.Espada, Rank: 1},
				{Suit: card.Basto, Rank: 3},
				{Suit: card.Oro, Rank: 7},
			},
			want: false,
		},
		{
			name: "two same suit = no flor",
			hand: []card.Card{
				{Suit: card.Copa, Rank: 4},
				{Suit: card.Copa, Rank: 6},
				{Suit: card.Espada, Rank: 2},
			},
			want: false,
		},
		{
			name: "two card hand = no flor",
			hand: []card.Card{
				{Suit: card.Oro, Rank: 5},
				{Suit: card.Oro, Rank: 6},
			},
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HasFlor(tt.hand, nil); got != tt.want {
				t.Errorf("HasFlor() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFlorScore(t *testing.T) {
	tests := []struct {
		name string
		hand []card.Card
		want int
	}{
		{
			name: "7+6+5 copa = 20+7+6+5=38",
			hand: []card.Card{
				{Suit: card.Copa, Rank: 7},
				{Suit: card.Copa, Rank: 6},
				{Suit: card.Copa, Rank: 5},
			},
			want: 38,
		},
		{
			name: "face cards all 0: 20+0+0+0=20",
			hand: []card.Card{
				{Suit: card.Basto, Rank: 10},
				{Suit: card.Basto, Rank: 11},
				{Suit: card.Basto, Rank: 12},
			},
			want: 20,
		},
		{
			name: "1+2+3 oro = 20+1+2+3=26",
			hand: []card.Card{
				{Suit: card.Oro, Rank: 1},
				{Suit: card.Oro, Rank: 2},
				{Suit: card.Oro, Rank: 3},
			},
			want: 26,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FlorScore(tt.hand, nil); got != tt.want {
				t.Errorf("FlorScore() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestFlorScore_HigherBeatsLower(t *testing.T) {
	high := []card.Card{
		{Suit: card.Espada, Rank: 7},
		{Suit: card.Espada, Rank: 6},
		{Suit: card.Espada, Rank: 5},
	}
	low := []card.Card{
		{Suit: card.Copa, Rank: 1},
		{Suit: card.Copa, Rank: 2},
		{Suit: card.Copa, Rank: 3},
	}
	if FlorScore(high, nil) <= FlorScore(low, nil) {
		t.Errorf("7+6+5 flor (%d) should beat 1+2+3 flor (%d)",
			FlorScore(high, nil), FlorScore(low, nil))
	}
}
