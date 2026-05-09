package rules

import "trucker/internal/card"

const (
	// Parda is the sentinel for a tied trick (no single winner).
	Parda = uint8(255)
	// Unresolved is the sentinel for a trick that has not yet been played.
	Unresolved = uint8(254)
)

// TrickWinner returns the seat index of the trick winner among plays.
// plays is indexed by seat; a zero-valued Card (Rank 0) means that seat didn't play.
// Cards must already be UY-transformed before calling (see card.UY).
// Returns (Parda, true) when the best cards are tied.
func TrickWinner(plays []card.Card) (winner uint8, parda bool) {
	bestPower := uint8(0)
	bestCount := 0
	bestSeat := Parda

	for seat, card := range plays {
		if card.Rank == 0 {
			continue // not played
		}
		p := cardPower(card)
		if p > bestPower {
			bestPower = p
			bestCount = 1
			bestSeat = uint8(seat)
		} else if p == bestPower {
			bestCount++
		}
	}

	if bestCount == 0 || bestCount > 1 {
		return Parda, true
	}
	return bestSeat, false
}

// HandWinner returns the seat indices of the hand winner(s).
// folded[seat]=true means that player folded; their trick wins lose value.
// Returns multiple seats only in the triple-parda case (pot splits among them).
// Cards in TrickResult must already be UY-transformed before calling (see card.UY).
func HandWinner(tricks [3]card.TrickResult, folded []bool) []uint8 {
	effective := [3]uint8{Unresolved, Unresolved, Unresolved}

	for t := 0; t < 3; t++ {
		tr := tricks[t]
		if len(tr.Cards) == 0 {
			continue
		}
		// Zero-out folded players so their cards don't count.
		plays := make([]card.Card, len(tr.Cards))
		copy(plays, tr.Cards)
		for seat := range plays {
			if seat < len(folded) && folded[seat] {
				plays[seat] = card.Card{}
			}
		}
		w, p := TrickWinner(plays)
		if p {
			effective[t] = Parda
		} else {
			effective[t] = w
		}
	}

	// Parda chain: trick 1 pardas → look at trick 2; trick 1+2 pardas → trick 3 winner.
	if effective[0] == Parda {
		if effective[1] == Parda || effective[1] == Unresolved {
			if effective[2] == Parda || effective[2] == Unresolved {
				return nonFoldedSeats(len(tricks[0].Cards), folded)
			}
			return []uint8{effective[2]}
		}
		return []uint8{effective[1]}
	}

	// Trick 1 has a winner. Trick 2 or 3 pardas → trick 1 winner.
	if effective[1] == Parda || effective[2] == Parda {
		return []uint8{effective[0]}
	}

	// No pardas: count trick wins per seat.
	wins := make(map[uint8]int)
	for t := 0; t < 3; t++ {
		if effective[t] != Parda && effective[t] != Unresolved {
			wins[effective[t]]++
		}
	}
	for seat, count := range wins {
		if count >= 2 {
			return []uint8{seat}
		}
	}

	// Triple parda: three distinct winners, one per trick.
	result := make([]uint8, 0, 3)
	seen := make(map[uint8]bool)
	for t := 0; t < 3; t++ {
		e := effective[t]
		if e != Parda && e != Unresolved && !seen[e] {
			result = append(result, e)
			seen[e] = true
		}
	}
	if len(result) == 0 {
		return nonFoldedSeats(len(tricks[0].Cards), folded)
	}
	return result
}

func nonFoldedSeats(n int, folded []bool) []uint8 {
	result := make([]uint8, 0, n)
	for i := 0; i < n; i++ {
		if i >= len(folded) || !folded[i] {
			result = append(result, uint8(i))
		}
	}
	return result
}
