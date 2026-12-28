package rules

import (
	"testing"

	"trucker/internal/card"
)

func TestPiezaOrder(t *testing.T) {
	muestra := card.Card{Suit: card.Oro, Rank: 1}
	prev := card.UY(card.Card{Suit: card.Oro, Rank: 2}, muestra)
	for _, r := range []card.Rank{4, 5, 11, 10} {
		c := card.UY(card.Card{Suit: card.Oro, Rank: r}, muestra)
		if !Beats(prev, c) {
			t.Errorf("%v does not beat %v", prev, c)
		}
		prev = c
	}
	if ancho := (card.Card{Suit: card.Espada, Rank: 1}); !Beats(prev, ancho) {
		t.Errorf("%v does not beat %v", prev, ancho)
	}
}

func TestMuestraScoring(t *testing.T) {
	c := func(r card.Rank, s card.Suit) card.Card { return card.Card{Rank: r, Suit: s} }
	plain, two := c(1, card.Oro), c(2, card.Oro)
	tests := []struct {
		name    string
		hand    []card.Card
		muestra card.Card
		flor    bool
		points  int
	}{
		{"2 pieza and 7", []card.Card{c(2, card.Oro), c(7, card.Espada), c(6, card.Copa)}, plain, false, 37},
		{"10 pieza and 2", []card.Card{c(10, card.Oro), c(2, card.Copa), c(1, card.Espada)}, plain, false, 29},
		{"11 pieza and 2", []card.Card{c(11, card.Oro), c(2, card.Copa), c(1, card.Espada)}, plain, false, 29},
		{"4 pieza and figures", []card.Card{c(4, card.Oro), c(10, card.Copa), c(12, card.Espada)}, plain, false, 29},
		{"5 pieza and 3", []card.Card{c(5, card.Oro), c(3, card.Copa), c(12, card.Espada)}, plain, false, 31},
		{"12 as the 2", []card.Card{c(12, card.Oro), c(7, card.Copa), c(4, card.Espada)}, two, false, 37},
		{"12 with a plain muestra", []card.Card{c(12, card.Oro), c(7, card.Copa), c(4, card.Espada)}, plain, false, 7},
		{"no pieza", []card.Card{c(7, card.Copa), c(6, card.Copa), c(2, card.Espada)}, plain, false, 33},
		{"flor, one suit", []card.Card{c(7, card.Copa), c(6, card.Copa), c(2, card.Copa)}, plain, true, 35},
		{"flor, muestra suit without piezas", []card.Card{c(7, card.Oro), c(6, card.Oro), c(3, card.Oro)}, plain, true, 36},
		{"flor, one pieza and a pair", []card.Card{c(7, card.Copa), c(2, card.Oro), c(6, card.Copa)}, plain, true, 43},
		{"flor, two piezas", []card.Card{c(5, card.Oro), c(10, card.Oro), c(6, card.Copa)}, plain, true, 41},
		{"flor, best three", []card.Card{c(2, card.Oro), c(4, card.Oro), c(5, card.Oro)}, plain, true, 47},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Bots pass hands with the piezas already marked and no muestra.
			for _, in := range []struct {
				hand    []card.Card
				muestra *card.Card
			}{{tt.hand, &tt.muestra}, {promote(tt.hand, &tt.muestra), nil}} {
				if got := HasFlor(in.hand, in.muestra); got != tt.flor {
					t.Fatalf("HasFlor = %v, want %v", got, tt.flor)
				}
				score := Score
				if tt.flor {
					score = FlorScore
				}
				if got := score(in.hand, in.muestra); got != tt.points {
					t.Errorf("points = %d, want %d", got, tt.points)
				}
			}
		})
	}
}
