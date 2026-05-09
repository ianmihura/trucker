package rules

import "trucker/internal/card"

// envidoValue returns the envido point value of a card's rank.
// Face cards (10, 11, 12) count 0; others count their rank.
func envidoValue(r card.Rank) int {
	if r >= 10 {
		return 0
	}
	return int(r)
}

// Score computes the envido score for the given hand (2 or 3 cards).
// muestra is accepted for API consistency but does not affect envido scoring
// (per the project decision: "Muestra contribution to envido is a separate rule — for now ignore").
// Returns a value in [0, 33].
func Score(hand []card.Card, _ *card.Card) int {
	// Group cards by suit.
	bySuit := make(map[card.Suit][]card.Card)
	for _, c := range hand {
		bySuit[c.Suit] = append(bySuit[c.Suit], c)
	}

	best := 0
	for _, cards := range bySuit {
		if len(cards) >= 2 {
			// Pick the two highest envido values from this suit group.
			vals := make([]int, len(cards))
			for i, c := range cards {
				vals[i] = envidoValue(c.Rank)
			}
			// Sort descending (simple for ≤3 cards).
			if len(vals) == 3 {
				if vals[0] < vals[1] {
					vals[0], vals[1] = vals[1], vals[0]
				}
				if vals[1] < vals[2] {
					vals[1], vals[2] = vals[2], vals[1]
				}
				if vals[0] < vals[1] {
					vals[0], vals[1] = vals[1], vals[0]
				}
			} else if len(vals) == 2 && vals[0] < vals[1] {
				vals[0], vals[1] = vals[1], vals[0]
			}
			score := 20 + vals[0] + vals[1]
			if score > best {
				best = score
			}
		} else {
			// Single card of this suit: contributes its raw envido value.
			v := envidoValue(cards[0].Rank)
			if v > best {
				best = v
			}
		}
	}
	return best
}
