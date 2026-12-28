package game

import "math/rand/v2"

// ranks in a Spanish deck (no 8 or 9)
var ALL_CARDS = []Card{
	{1, 'e'}, {1, 'b'},
	{7, 'e'}, {7, 'o'},
	{3, 'e'}, {3, 'b'}, {3, 'o'}, {3, 'c'},
	{2, 'e'}, {2, 'b'}, {2, 'o'}, {2, 'c'},
	{1, 'o'}, {1, 'c'},
	{12, 'e'}, {12, 'b'}, {12, 'o'}, {12, 'c'},
	{11, 'e'}, {11, 'b'}, {11, 'o'}, {11, 'c'},
	{10, 'e'}, {10, 'b'}, {10, 'o'}, {10, 'c'},
	{7, 'b'}, {7, 'c'},
	{6, 'e'}, {6, 'b'}, {6, 'o'}, {6, 'c'},
	{5, 'e'}, {5, 'b'}, {5, 'o'}, {5, 'c'},
	{4, 'e'}, {4, 'b'}, {4, 'o'}, {4, 'c'},
}

var spanishRanks = []Rank{1, 2, 3, 4, 5, 6, 7, 10, 11, 12}

var allSuits = []Suit{Espada, Basto, Oro, Copa}

// NewDeck returns all 40 cards of a Spanish deck in a fixed order.
func NewDeck() []Card {
	return append([]Card(nil), ALL_CARDS...)
}

// Shuffles the deck passed, does not copy.
// Pass a seeded *rand.Rand for deterministic tests.
func Shuffle(deck []Card, rng *rand.Rand) []Card {
	rng.Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })
	return deck
}

// DealResult holds the dealt hands and the remaining deck (muestra drawn from top of remaining).
type DealResult struct {
	Hands   [][]Card // Hands[seat] = 3 cards
	Muestra *Card    // nil if not drawn
}

// Deal deals 3 cards to each of k players from the deck, optionally drawing a muestra card.
// Returns an error-free result; panics if the deck is too small (40 cards always suffices for ≤10 players + muestra).
func Deal(deck []Card, k int, withMuestra bool) DealResult {
	hands := make([][]Card, k)
	idx := 0
	for i := range hands {
		hands[i] = deck[idx : idx+3]
		idx += 3
	}
	var muestra *Card
	if withMuestra {
		m := deck[idx]
		muestra = &m
		idx++
	}
	return DealResult{
		Hands:   hands,
		Muestra: muestra,
	}
}
