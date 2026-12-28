package rules

import "trucker/internal/card"

// HasFlor reports whether the hand is a flor: three cards of one suit, two or
// more piezas, or one pieza and two other cards that share a suit.
func HasFlor(hand []card.Card, muestra *card.Card) bool {
	if len(hand) != 3 {
		return false
	}
	hand = promote(hand, muestra)
	switch countPiezas(hand) {
	case 0:
		return hand[0].Suit == hand[1].Suit && hand[1].Suit == hand[2].Suit
	case 1:
		// The pieza differs from both others, so any equal pair is the other two.
		return hand[0].Suit == hand[1].Suit || hand[1].Suit == hand[2].Suit || hand[0].Suit == hand[2].Suit
	default:
		return true
	}
}

// FlorScore returns the flor score for comparing two flors.
// Formula: 20 + sum of envido values of all three cards.
// A flor always beats any envido score; FlorScore is only used to break ties between two flors.
func FlorScore(hand []card.Card, muestra *card.Card) int {
	sum := 0
	for _, c := range promote(hand, muestra) {
		sum += envidoValue(c)
	}
	return 20 + sum
}
