package game

import (
	"sort"
	"trucker/internal/game/rules"
)

// settle resolves the hand: awards pots, then either starts the next hand
// or ends the match. It is called from within the closing action's Apply.
func (m *Match) settle() []Event {
	var evs []Event

	// Walkover: only one non-folded player — no tricks needed.
	// EvEnvidoWon is intentionally NOT emitted here: a truco walkover means
	// nobody actively contested envido in a way that requires proof, so no reveal fires.
	var winners []Seat
	if m.activeSeatCount() == 1 {
		for i, pl := range m.Players {
			if pl != nil && !pl.Folded {
				winners = []Seat{Seat(i)}
				break
			}
		}
	} else {
		winners = rules.HandWinner(m.Tricks, m.foldedSeats())
	}
	evs = append(evs, m.emit(Event{Kind: EvHandWon, Winners: winners}))

	// Reveal envido winner's hand if envido was played this hand.
	if m.envidoWinnerSeat.OK {
		evs = append(evs, m.emit(Event{
			Kind:  EvEnvidoReveal,
			Seat:  m.envidoWinnerSeat,
			Cards: m.getPlayerFullHand(m.envidoWinnerSeat.Seat),
		}))
	}

	// A played envido is already paid, so this only refunds an unplayed blind to the BB.
	evs = append(evs, m.awardEnvidoPot()...)

	// Award main pot via side-pot tiers.
	evs = append(evs, m.awardMainPot(winners)...)

	// Next hand or game over.
	evs = append(evs, m.advanceMatch()...)

	return evs
}

// foldedSeats marks the seats out of truco: folded or empty.
func (m *Match) foldedSeats() []bool {
	folded := make([]bool, len(m.Players))
	for i, p := range m.Players {
		folded[i] = p == nil || p.Folded
	}
	return folded
}

// awardMainPot distributes the main pot accounting for all-in side pots.
func (m *Match) awardMainPot(winners []Seat) []Event {
	if len(winners) == 0 || m.MainPot == 0 {
		return nil
	}

	// Collect unique commitment tiers in ascending order.
	tiers := make([]int, 0, len(m.Players))
	seen := make(map[int]bool)
	for _, p := range m.Players {
		if p != nil && !seen[p.CommittedThisHand] && p.CommittedThisHand > 0 {
			tiers = append(tiers, p.CommittedThisHand)
			seen[p.CommittedThisHand] = true
		}
	}
	sort.Ints(tiers)

	var evs []Event
	prev := 0
	for _, tier := range tiers {
		delta := tier - prev
		// How many players contributed to this tier?
		contributors := 0
		for _, p := range m.Players {
			if p != nil && p.CommittedThisHand >= tier {
				contributors++
			}
		}
		tierPot := delta * contributors

		// Eligible winners: overall winners who contributed at least this tier.
		eligible := make([]Seat, 0)
		for _, w := range winners {
			if int(m.Players[w].CommittedThisHand) >= tier {
				eligible = append(eligible, w)
			}
		}
		if len(eligible) == 0 {
			// The winners are all-in below this tier. Settle it on tricks among
			// the non-folded players who reached it.
			out := make([]bool, len(m.Players))
			contested := false
			for i, p := range m.Players {
				out[i] = p == nil || p.Folded || p.CommittedThisHand < tier
				contested = contested || !out[i]
			}
			if contested {
				eligible = rules.HandWinner(m.Tricks, out)
			}
		}

		// Final safety: if still no eligible (e.g. everyone else folded),
		// give to the hand winners anyway.
		if len(eligible) == 0 {
			eligible = winners
		}

		share := tierPot / len(eligible)
		remainder := tierPot % len(eligible)
		for i, w := range eligible {
			award := share
			if i == 0 {
				award += remainder
			}
			evs = append(evs, m.emit(Event{Kind: EvPotAwarded, Seat: At(w), Amount: award}))
		}
		prev = tier
	}
	return evs
}

// awardEnvidoPot awards the envido side pot to the best declarer.
// Like the main pot it is split into tiers by EnvidoCommitted, so an all-in
// player only wins what each opponent could match. Each tier goes to the best
// declarer who reached it; ties go to the first seat in SB-relative order.
func (m *Match) awardEnvidoPot() []Event {
	if m.EnvidoPot == 0 {
		return nil
	}

	n := Seat(len(m.Players))
	order := make([]Seat, 0, n)
	for i := range n {
		order = append(order, (m.handSBSeat.Seat+i)%n)
	}

	// best returns the best declarer who committed at least minCommit, or NoSeat.
	best := func(minCommit int) OptSeat {
		bestSeat := NoSeat
		for _, seat := range order {
			p := m.Players[seat]
			score := m.EnvidoScores[seat]
			if p == nil || p.EnvidoFolded || score.Kind == EnvidoKindUndeclared || p.EnvidoCommitted < minCommit {
				continue
			}
			if !bestSeat.OK || envidoBeats(score, m.EnvidoScores[bestSeat.Seat]) {
				bestSeat = At(seat)
			}
		}
		return bestSeat
	}

	top := best(0)
	if !top.OK {
		// Nobody raised envido — refund the blind to BB using frozen hand seat.
		if m.playerAt(m.handBBSeat) != nil {
			return []Event{m.emit(Event{Kind: EvPotAwarded, Seat: m.handBBSeat, Amount: m.EnvidoPot, EnvidoCtx: true, Refund: true})}
		}
		return nil
	}

	tiers := make([]int, 0, n)
	seen := make(map[int]bool)
	for _, p := range m.Players {
		if p != nil && p.EnvidoCommitted > 0 && !seen[p.EnvidoCommitted] {
			tiers = append(tiers, p.EnvidoCommitted)
			seen[p.EnvidoCommitted] = true
		}
	}
	sort.Ints(tiers)

	awards := make([]int, n)
	paid, prev := 0, 0
	for _, tier := range tiers {
		contributors := 0
		for _, p := range m.Players {
			if p != nil && p.EnvidoCommitted >= tier {
				contributors++
			}
		}
		tierPot := (tier - prev) * contributors
		w := best(tier)
		if !w.OK {
			w = top // every contributor to this tier folded
		}
		awards[w.Seat] += tierPot
		paid += tierPot
		prev = tier
	}
	if paid < m.EnvidoPot {
		awards[top.Seat] += m.EnvidoPot - paid
	}

	var evs []Event
	for _, seat := range order {
		if awards[seat] > 0 {
			evs = append(evs, m.emit(Event{Kind: EvPotAwarded, Seat: At(seat), Amount: awards[seat], EnvidoCtx: true}))
		}
	}

	// Only stage a reveal when the win was actively contested — i.e. at least two
	// players had declared scores compared. A single declarer is a walkover: no
	// score was disputed, so there is nothing to prove (rules.md L209).
	declarers := 0
	for _, seat := range order {
		p := m.Players[seat]
		if p != nil && !p.EnvidoFolded && m.EnvidoScores[seat].Kind != EnvidoKindUndeclared {
			declarers++
		}
	}
	if declarers >= 2 {
		m.emit(Event{Kind: EvEnvidoWon, Seat: top})
	}

	return evs
}

// envidoBeats reports whether a strictly beats b. Flor beats any points score.
func envidoBeats(a, b EnvidoScore) bool {
	aFlor, bFlor := a.Kind == EnvidoKindFlor, b.Kind == EnvidoKindFlor
	if aFlor != bFlor {
		return aFlor
	}
	return a.Points > b.Points
}

// advanceMatch signals the hand is settled; the room schedules the next hand.
func (m *Match) advanceMatch() []Event {
	m.setActor(NoSeat) // nobody acts until the next hand

	// Broke players keep their seat until the next hand, so everyone sees their cards.
	var evs []Event
	solvent := 0
	for i, p := range m.Players {
		if p == nil {
			continue
		}
		if p.Chips == 0 {
			evs = append(evs, m.emit(Event{Kind: EvPlayerEliminated, Seat: At(Seat(i))}))
		} else if !p.Left {
			solvent++
		}
	}
	if solvent < 2 {
		return append(evs, m.endMatch()...)
	}
	m.moveTo(m.StateID, Settled, NoSeat)
	return append(evs, Event{Kind: EvSettled})
}
