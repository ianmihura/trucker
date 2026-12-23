package game

import (
	"sort"
	"trucker/internal/game/rules"
)

// settle resolves the hand: awards pots, then either starts the next hand
// or ends the match. It is called from within the closing action's Apply.
func (m *Match) settle() []Event {
	var evs []Event

	// Build folded array for HandWinner.
	n := len(m.Players)
	folded := make([]bool, n)
	for i, p := range m.Players {
		if p == nil {
			folded[i] = true
		} else {
			folded[i] = p.Folded
		}
	}

	// Walkover: only one non-folded player — no tricks needed.
	// m.envidoWinnerSeat is intentionally NOT set here: a truco walkover means
	// nobody actively contested envido in a way that requires proof, so no reveal fires.
	var winners []uint8
	if m.activeSeatCount() == 1 {
		for i, pl := range m.Players {
			if pl != nil && !pl.Folded {
				// Award envido pot directly: awardEnvidoPot() requires a declared
				// score and falls back to BB, which may have folded. Winner takes all.
				if m.EnvidoPot > 0 {
					m.Players[i].Chips += m.EnvidoPot
					evs = append(evs, Event{Kind: EvPotAwarded, Seat: uint8(i), Amount: m.EnvidoPot, EnvidoCtx: true})
					m.EnvidoPot = 0
				}
				winners = []uint8{uint8(i)}
				break
			}
		}
	} else {
		winners = rules.HandWinner(m.Tricks, folded)
	}
	evs = append(evs, Event{Kind: EvHandWon, Winners: winners})

	// Reveal envido winner's hand if envido was played this hand.
	if m.envidoWinnerSeat != 255 {
		evs = append(evs, Event{
			Kind:  EvEnvidoReveal,
			Seat:  m.envidoWinnerSeat,
			Cards: m.getPlayerFullHand(m.envidoWinnerSeat),
		})
	}

	// Award main pot via side-pot tiers.
	evs = append(evs, m.awardMainPot(winners)...)

	// Award remaining envido pot to truco winner(s) if nobody declared envido.
	// After this, awardEnvidoPot() becomes a no-op (pot is 0). m.envidoWinnerSeat
	// is intentionally NOT set: nobody declared a score, so no reveal is owed.
	if m.EnvidoPot > 0 && len(winners) > 0 {
		share := m.EnvidoPot / len(winners)
		remainder := m.EnvidoPot % len(winners)
		for i, w := range winners {
			if m.Players[w] != nil {
				award := share
				if i == 0 {
					award += remainder
				}
				m.Players[w].Chips += award
				evs = append(evs, Event{Kind: EvPotAwarded, Seat: w, Amount: award})
			}
		}
		m.EnvidoPot = 0
	}

	// Award envido pot (handles declared envido; no-op if already awarded above).
	evs = append(evs, m.awardEnvidoPot()...)

	// Next hand or game over.
	evs = append(evs, m.advanceMatch()...)

	return evs
}

// awardMainPot distributes the main pot accounting for all-in side pots.
func (m *Match) awardMainPot(winners []uint8) []Event {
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
		eligible := make([]uint8, 0)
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
			m.Players[w].Chips += award
			evs = append(evs, Event{Kind: EvPotAwarded, Seat: w, Amount: award})
		}
		prev = tier
	}
	m.MainPot = 0
	return evs
}

// awardEnvidoPot awards the envido side pot to the best non-folded declarer.
// Like the main pot it is split into tiers by EnvidoCommitted, so an all-in
// player only wins what each opponent could match. Each tier goes to the best
// declarer who reached it; ties go to the first seat in SB-relative order.
func (m *Match) awardEnvidoPot() []Event {
	if m.EnvidoPot == 0 {
		return nil
	}

	_, sbSeat := m.sbSeatOnly()
	n := uint8(len(m.Players))
	order := make([]uint8, 0, n)
	for i := uint8(0); i < n; i++ {
		order = append(order, (sbSeat+i)%n)
	}

	// best returns the best declarer who committed at least minCommit, or 255.
	best := func(minCommit int) uint8 {
		bestSeat := uint8(255)
		for _, seat := range order {
			p := m.Players[seat]
			score := m.EnvidoScores[seat]
			if p == nil || p.Folded || p.EnvidoFolded || score.Kind == EnvidoKindUndeclared || p.EnvidoCommitted < minCommit {
				continue
			}
			if bestSeat == 255 || envidoBeats(score, m.EnvidoScores[bestSeat]) {
				bestSeat = seat
			}
		}
		return bestSeat
	}

	top := best(0)
	if top == 255 {
		// Nobody raised envido — refund the blind to BB using frozen hand seat.
		bbSeat := m.handBBSeat
		if m.Players[bbSeat] != nil {
			ev := Event{Kind: EvPotAwarded, Seat: bbSeat, Amount: m.EnvidoPot, EnvidoCtx: true}
			m.Players[bbSeat].Chips += m.EnvidoPot
			m.EnvidoPot = 0
			return []Event{ev}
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
		if w == 255 {
			w = top // every contributor to this tier folded
		}
		awards[w] += tierPot
		paid += tierPot
		prev = tier
	}
	if paid < m.EnvidoPot {
		awards[top] += m.EnvidoPot - paid
	}

	var evs []Event
	for _, seat := range order {
		if awards[seat] > 0 {
			m.Players[seat].Chips += awards[seat]
			evs = append(evs, Event{Kind: EvPotAwarded, Seat: seat, Amount: awards[seat], EnvidoCtx: true})
		}
	}
	m.EnvidoPot = 0

	// Only stage a reveal when the win was actively contested — i.e. at least two
	// players had declared scores compared. A single declarer is a walkover: no
	// score was disputed, so there is nothing to prove (rules.md L209).
	declarers := 0
	for _, seat := range order {
		p := m.Players[seat]
		if p != nil && !p.Folded && !p.EnvidoFolded && m.EnvidoScores[seat].Kind != EnvidoKindUndeclared {
			declarers++
		}
	}
	if declarers >= 2 {
		m.envidoWinnerSeat = top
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
	// Remove broke players and count survivors in one pass.
	var evs []Event
	solvent := 0
	for i, p := range m.Players {
		if p == nil {
			continue
		}
		if p.Chips == 0 {
			m.Players[i] = nil
			evs = append(evs, Event{Kind: EvPlayerEliminated, Seat: uint8(i)})
		} else {
			solvent++
		}
	}

	if solvent >= 2 {
		m.Stage = Settled
		return append(evs, Event{Kind: EvSettled})
	}

	// One player has all chips: game over.
	var winner uint8 = 255
	for _, p := range m.Players {
		if p != nil {
			winner = p.Seat
			break
		}
	}
	m.CState = &EndState{match: m}
	m.StateID = StateEnd
	m.Stage = Settled
	return append(evs, Event{Kind: EvGameOver, Seat: winner})
}
