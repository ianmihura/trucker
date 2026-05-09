package rules

import "trucker/internal/card"

// HasFlor reports whether the hand contains three cards of the same suit.
// muestra is accepted for API consistency; per current rules it does not affect detection.
func HasFlor(hand []card.Card, _ *card.Card) bool {
	if len(hand) != 3 {
		return false
	}
	return hand[0].Suit == hand[1].Suit && hand[1].Suit == hand[2].Suit
}

// FlorScore returns the flor score for comparing two flors.
// Formula: 20 + sum of envido values of all three cards.
// A flor always beats any envido score; FlorScore is only used to break ties between two flors.
func FlorScore(hand []card.Card, _ *card.Card) int {
	sum := 0
	for _, c := range hand {
		sum += envidoValue(c.Rank)
	}
	return 20 + sum
}
