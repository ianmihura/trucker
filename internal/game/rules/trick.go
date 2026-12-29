package rules

import (
	"slices"

	"trucker/internal/card"
)

const (
	// Parda is the sentinel for a tied trick (no single winner).
	Parda = uint8(255)
	// Unresolved is the sentinel for a trick that has not yet been played.
	Unresolved = uint8(254)
)

// TrickBest returns every seat that played the best card. Two or more seats means a parda.
// plays is indexed by seat; a zero-valued Card (Rank 0) means that seat didn't play.
// Cards must already be UY-transformed before calling (see card.UY).
func TrickBest(plays []card.Card) []uint8 {
	var best []uint8
	bestPower := uint8(0)
	for seat, c := range plays {
		if c.Rank == 0 {
			continue // not played
		}
		switch p := cardPower(c); {
		case p > bestPower:
			bestPower = p
			best = []uint8{uint8(seat)}
		case p == bestPower:
			best = append(best, uint8(seat))
		}
	}
	return best
}

// TrickWinner returns the seat index of the trick winner among plays, or
// (Parda, true) when the best cards are tied. See TrickBest for plays.
func TrickWinner(plays []card.Card) (winner uint8, parda bool) {
	best := TrickBest(plays)
	if len(best) != 1 {
		return Parda, true
	}
	return best[0], false
}

// halfPoints scores the hand per seat: 2 for winning a trick, 1 for tying it.
// Folded players' cards don't count.
func halfPoints(tricks []card.TrickResult, folded []bool) []int {
	points := make([]int, len(folded))
	for _, tr := range tricks {
		plays := make([]card.Card, len(tr.Cards))
		copy(plays, tr.Cards)
		for seat := range plays {
			if seat < len(folded) && folded[seat] {
				plays[seat] = card.Card{}
			}
		}
		best := TrickBest(plays)
		for _, seat := range best {
			if len(best) == 1 {
				points[seat] += 2
			} else {
				points[seat]++
			}
		}
	}
	return points
}

// HandWinner returns the seats with the most points; several seats split the pot.
// A trick is worth one point to its winner, or half a point to each player who ties it.
// folded[seat]=true means that player folded; their trick wins lose value.
// Cards in TrickResult must already be UY-transformed before calling (see card.UY).
func HandWinner(tricks [3]card.TrickResult, folded []bool) []uint8 {
	points := halfPoints(tricks[:], folded)
	top := slices.Max(points)
	var winners []uint8
	for seat, p := range points {
		if p == top && !folded[seat] {
			winners = append(winners, uint8(seat))
		}
	}
	return winners
}

// DecidedAfterTwo reports whether the third trick can no longer change the winner:
// one player leads by more than the point it is worth.
func DecidedAfterTwo(tricks [3]card.TrickResult, folded []bool) bool {
	points := halfPoints(tricks[:2], folded)
	slices.Sort(points)
	n := len(points)
	return n >= 2 && points[n-1]-points[n-2] > 2
}
