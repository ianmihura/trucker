package rules

import (
	"slices"

	"trucker/internal/card"
)

// envidoValue returns the envido point value of a card.
// Face cards (10, 11, 12) count 0; others count their rank. Piezas have their own values.
func envidoValue(c card.Card) int {
	if c.Suit == card.Pieza {
		switch c.Rank {
		case 2:
			return 10
		case 4:
			return 9
		case 5:
			return 8
		default: // 10, 11
			return 7
		}
	}
	if c.Rank >= 10 {
		return 0
	}
	return int(c.Rank)
}

// promote returns the hand with its piezas marked. A nil muestra leaves it as is.
func promote(hand []card.Card, muestra *card.Card) []card.Card {
	if muestra == nil {
		return hand
	}
	out := make([]card.Card, len(hand))
	for i, c := range hand {
		out[i] = card.UY(c, *muestra)
	}
	return out
}

func countPiezas(hand []card.Card) int {
	n := 0
	for _, c := range hand {
		if c.Suit == card.Pieza {
			n++
		}
	}
	return n
}

// Score computes the envido score for the given hand (2 or 3 cards).
// Returns a value in [0, 33], or up to 37 with a pieza. The hand may already hold
// piezas (see card.UY); then muestra can be nil.
func Score(hand []card.Card, muestra *card.Card) int {
	hand = promote(hand, muestra)

	// A pieza pairs with any card, whatever its suit.
	if countPiezas(hand) > 0 {
		return 20 + topTwo(hand)
	}

	bySuit := make(map[card.Suit][]card.Card)
	for _, c := range hand {
		bySuit[c.Suit] = append(bySuit[c.Suit], c)
	}
	best := 0
	for _, cards := range bySuit {
		score := topTwo(cards)
		if len(cards) >= 2 {
			score += 20
		}
		best = max(best, score)
	}
	return best
}

// topTwo sums the two highest envido values.
func topTwo(cards []card.Card) int {
	vals := make([]int, len(cards))
	for i, c := range cards {
		vals[i] = envidoValue(c)
	}
	slices.Sort(vals)
	sum := 0
	for _, v := range vals[max(len(vals)-2, 0):] {
		sum += v
	}
	return sum
}
