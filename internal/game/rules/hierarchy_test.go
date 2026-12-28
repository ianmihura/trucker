package rules

import (
	"testing"
	"trucker/internal/card"
)

var (
	c1e  = card.Card{Suit: card.Espada, Rank: 1} // bravo #1
	c1b  = card.Card{Suit: card.Basto, Rank: 1}  // bravo #2
	c7e  = card.Card{Suit: card.Espada, Rank: 7} // bravo #3
	c7o  = card.Card{Suit: card.Oro, Rank: 7}    // bravo #4
	c3e  = card.Card{Suit: card.Espada, Rank: 3} // rank 3 (best regular)
	c3b  = card.Card{Suit: card.Basto, Rank: 3}
	c2c  = card.Card{Suit: card.Copa, Rank: 2}
	c12o = card.Card{Suit: card.Oro, Rank: 12}
	c4e  = card.Card{Suit: card.Espada, Rank: 4} // weakest regular
	c7b  = card.Card{Suit: card.Basto, Rank: 7}  // not a bravo
	c7c  = card.Card{Suit: card.Copa, Rank: 7}   // not a bravo
	c1o  = card.Card{Suit: card.Oro, Rank: 1}    // not a bravo
	c1c  = card.Card{Suit: card.Copa, Rank: 1}   // not a bravo
)

func TestBeats_BravoOrder(t *testing.T) {
	tests := []struct {
		name string
		a, b card.Card
		want bool
	}{
		{"1E beats 1B", c1e, c1b, true},
		{"1E beats 7E", c1e, c7e, true},
		{"1E beats 7O", c1e, c7o, true},
		{"1B beats 7E", c1b, c7e, true},
		{"1B beats 7O", c1b, c7o, true},
		{"7E beats 7O", c7e, c7o, true},
		{"1B does not beat 1E", c1b, c1e, false},
		{"7O does not beat 7E", c7o, c7e, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Beats(tt.a, tt.b); got != tt.want {
				t.Errorf("Beats(%v, %v) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestBeats_BravoBeatRegular(t *testing.T) {
	bravos := []card.Card{c1e, c1b, c7e, c7o}
	regulars := []card.Card{c3e, c2c, c12o, c4e, c7b, c7c, c1o, c1c}
	for _, bravo := range bravos {
		for _, reg := range regulars {
			if !Beats(bravo, reg) {
				t.Errorf("bravo %v should beat regular %v", bravo, reg)
			}
			if Beats(reg, bravo) {
				t.Errorf("regular %v should not beat bravo %v", reg, bravo)
			}
		}
	}
}

func TestBeats_RegularRankOrder(t *testing.T) {
	// 3 > 2 > 1(non-bravo) > 12 > 11 > 10 > 7(non-bravo) > 6 > 5 > 4
	ordered := []card.Card{
		{Suit: card.Copa, Rank: 3},
		{Suit: card.Copa, Rank: 2},
		{Suit: card.Copa, Rank: 1},
		{Suit: card.Copa, Rank: 12},
		{Suit: card.Copa, Rank: 11},
		{Suit: card.Copa, Rank: 10},
		{Suit: card.Copa, Rank: 7},
		{Suit: card.Copa, Rank: 6},
		{Suit: card.Copa, Rank: 5},
		{Suit: card.Copa, Rank: 4},
	}
	for i := 0; i < len(ordered)-1; i++ {
		a, b := ordered[i], ordered[i+1]
		if !Beats(a, b) {
			t.Errorf("%v should beat %v", a, b)
		}
		if Beats(b, a) {
			t.Errorf("%v should not beat %v", b, a)
		}
	}
}

func TestParda_SameRankDifferentSuit(t *testing.T) {
	tests := []struct {
		a, b card.Card
	}{
		{c3e, c3b},
		{c2c, card.Card{Suit: card.Espada, Rank: 2}},
		{c7b, c7c},
	}
	for _, tt := range tests {
		if !Tied(tt.a, tt.b) {
			t.Errorf("expected parda between %v and %v", tt.a, tt.b)
		}
		if Beats(tt.a, tt.b) || Beats(tt.b, tt.a) {
			t.Errorf("parda cards should not beat each other: %v vs %v", tt.a, tt.b)
		}
	}
}

func TestBeats_PiezaAboveBravo(t *testing.T) {
	// Piezas (muestra-suit cards of rank 2/4/5/10/11, transformed via card.UY)
	// outrank all bravos. hierarchy.go sees only the already-transformed card.
	muestra := card.Card{Suit: card.Copa, Rank: 7}
	pieza2 := card.UY(card.Card{Suit: card.Copa, Rank: 2}, muestra) // score 19
	pieza4 := card.UY(card.Card{Suit: card.Copa, Rank: 4}, muestra) // score 18

	if !Beats(pieza2, c1e) {
		t.Error("pieza-2 should beat bravo 1-Espada")
	}
	if !Beats(pieza2, pieza4) {
		t.Error("pieza-2 should beat pieza-4")
	}
	if Beats(pieza4, pieza2) {
		t.Error("pieza-4 should not beat pieza-2")
	}
	if !Tied(pieza4, pieza4) {
		t.Error("same pieza card should tie itself")
	}
}

func TestUY_12ReplacesPiezaMuestra(t *testing.T) {
	oro12 := card.Card{Suit: card.Oro, Rank: 12}
	for _, r := range []card.Rank{2, 4, 5, 10, 11} {
		got := card.UY(oro12, card.Card{Suit: card.Oro, Rank: r})
		if want := (card.Card{Suit: card.Pieza, Rank: r}); got != want {
			t.Errorf("muestra %d: 12 became %v, want %v", r, got, want)
		}
	}
	if got := card.UY(oro12, card.Card{Suit: card.Oro, Rank: 7}); got != oro12 {
		t.Errorf("plain muestra: 12 became %v", got)
	}
	if got := card.UY(oro12, card.Card{Suit: card.Copa, Rank: 2}); got != oro12 {
		t.Errorf("other suit: 12 became %v", got)
	}
}
