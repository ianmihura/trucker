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
	if m.envidoWinnerSeat != 255 && len(m.envidoWinnerHand) > 0 {
		evs = append(evs, Event{
			Kind:  EvEnvidoReveal,
			Seat:  m.envidoWinnerSeat,
			Cards: m.envidoWinnerHand,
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
			// Winners were all-in below this tier; find best non-folded player
			// who contributed to this tier and is not a winner.
			for i, p := range m.Players {
				if p != nil && !p.Folded && p.CommittedThisHand >= tier {
					eligible = append(eligible, uint8(i))
					break
				}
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

// awardEnvidoPot awards the envido side pot to the highest non-folded declarer.
func (m *Match) awardEnvidoPot() []Event {
	if m.EnvidoPot == 0 {
		return nil
	}

	// Find best envido score among non-folded players with declared scores.
	// Iterate in SB-relative order so the first best score encountered wins ties.
	bestSeat := uint8(255)
	var bestScore EnvidoScore
	florWinner := uint8(255)
	declarerCount := 0 // how many seats had eligible declared scores

	_, sbSeat := m.sbSeatOnly()
	n := uint8(len(m.Players))
	for i := uint8(0); i < n; i++ {
		seat := (sbSeat + i) % n
		score := m.EnvidoScores[seat]
		p := m.Players[seat]
		if p == nil || p.Folded || p.EnvidoFolded || !score.IsDeclared() || score.IsSonBuenas() {
			continue
		}
		declarerCount++
		// Flor beats all normal scores.
		if score.IsFlor() {
			if florWinner == 255 {
				florWinner = seat
				bestSeat = seat
				bestScore = score
			} else {
				// Compare flor scores; first encountered wins ties (SB-relative).
				if score.Points() > bestScore.Points() {
					bestSeat = seat
					bestScore = score
				}
			}
			continue
		}
		if florWinner != 255 {
			continue // flor beats any normal envido
		}
		// First encountered wins ties (SB-relative).
		if bestSeat == 255 || score.Points() > bestScore.Points() {
			bestSeat = seat
			bestScore = score
		}
	}

	if bestSeat == 255 {
		// Nobody raised envido — refund the blind to BB using frozen hand seat.
		bbSeat := m.handBBSeat
		if m.Players[bbSeat] != nil && m.EnvidoPot > 0 {
			m.Players[bbSeat].Chips += m.EnvidoPot
			ev := Event{Kind: EvPotAwarded, Seat: bbSeat, Amount: m.EnvidoPot, EnvidoCtx: true}
			m.EnvidoPot = 0
			return []Event{ev}
		}
		return nil
	}

	p := m.Players[bestSeat]
	p.Chips += m.EnvidoPot
	ev := Event{Kind: EvPotAwarded, Seat: bestSeat, Amount: m.EnvidoPot, EnvidoCtx: true}
	m.EnvidoPot = 0

	// Only stage a reveal when the win was actively contested — i.e. at least two
	// players had declared scores compared. A single declarer is a walkover: no
	// score was disputed, so there is nothing to prove (rules.md L209).
	if declarerCount >= 2 {
		m.envidoWinnerSeat = bestSeat
		hand := make([]Card, 0, len(p.Played)+len(p.Hand))
		hand = append(hand, p.Played...)
		hand = append(hand, p.Hand...)
		m.envidoWinnerHand = hand
	}

	return []Event{ev}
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
