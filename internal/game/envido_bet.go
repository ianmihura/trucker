package game

import (
	"fmt"
	"time"
	"trucker/internal/game/rules"
)

// EnvidoBettingState handles check/call/raise/fold on the envido side pot.
// It can be entered from any non-folded player during PreFlop.
// On close (all bets matched), auto-announces scores and awards the envido pot
// in closeEnvidoBetting, then ResumeFromEnvido returns to the previous state.
// On all-but-one fold, refunds the pot and returns to the previous state.
type EnvidoBettingState struct {
	match    *Match
	returnTo StateID // StatePreFlopBlind, StateMidHandTrucoRaise, or StatePlaying
}

func (s *EnvidoBettingState) StateID() StateID { return StateEnvidoBetting }

func (s *EnvidoBettingState) ValidActions(m *Match, seat int) []ActionKind {
	if uint8(seat) != m.ActorSeat {
		return nil
	}
	p := m.Players[seat]
	if p.Folded || p.EnvidoFolded {
		return nil
	}
	if p.Chips == 0 {
		return nil
	}
	actions := []ActionKind{Fold}
	owed := m.CurrentBet - p.BetThisRound
	if owed <= 0 {
		actions = append(actions, Check)
	} else {
		actions = append(actions, Call)
	}
	if p.Chips >= owed+m.BB {
		actions = append(actions, Raise)
	}
	return actions
}

func (s *EnvidoBettingState) Apply(m *Match, a Action) ([]Event, error) {
	if a.Seat != m.ActorSeat {
		return nil, fmt.Errorf("not your turn")
	}
	p := m.Players[a.Seat]
	if p.Folded {
		return nil, fmt.Errorf("seat %d is folded", a.Seat)
	}

	var evs []Event

	switch a.Kind {
	case Fold:
		// EnvidoFolded: player exits the envido pot only; they keep playing truco.
		p.EnvidoFolded = true
		p.EnvidoActed = true
		evs = append(evs, Event{Kind: EvFolded, Seat: a.Seat, EnvidoCtx: true})

		// If all-but-one folded from envido, refund pot to the last remaining envido player.
		// Do NOT set m.envidoWinnerSeat here — the winner took the pot without announcing,
		// so no end-of-hand card reveal should fire.
		if m.envidoActiveSeatCount() <= 1 {
			for i, pl := range m.Players {
				if pl != nil && !pl.Folded && !pl.EnvidoFolded {
					m.Players[i].Chips += m.EnvidoPot
					evs = append(evs, Event{Kind: EvPotAwarded, Seat: uint8(i), Amount: m.EnvidoPot, EnvidoCtx: true})
					m.EnvidoPot = 0
					break
				}
			}
			m.envidoPhase = EnvidoDone
			evs = append(evs, m.ResumeFromEnvido()...)
			return evs, nil
		}

	case Check:
		owed := m.CurrentBet - p.BetThisRound
		if owed > 0 {
			return nil, fmt.Errorf("cannot check: must call %d", owed)
		}
		p.EnvidoActed = true
		evs = append(evs, Event{Kind: EvChecked, Seat: a.Seat, EnvidoCtx: true})

	case Call:
		owed := m.CurrentBet - p.BetThisRound
		if owed <= 0 {
			return nil, fmt.Errorf("nothing to call; use check")
		}
		actual := min(p.Chips, owed)
		p.Chips -= actual
		p.BetThisRound += actual
		p.EnvidoCommitted += actual
		p.EnvidoActed = true
		m.EnvidoPot += actual
		evs = append(evs, Event{Kind: EvCalled, Seat: a.Seat, Amount: actual, EnvidoCtx: true})

	case Raise:
		if a.Amount < m.CurrentBet+m.BB {
			return nil, fmt.Errorf("envido raise must be at least %d (current %d + 1 BB %d)", m.CurrentBet+m.BB, m.CurrentBet, m.BB)
		}
		owed := a.Amount - p.BetThisRound
		if p.Chips < owed {
			return nil, fmt.Errorf("not enough chips")
		}
		p.Chips -= owed
		p.BetThisRound += owed
		p.EnvidoCommitted += owed
		p.EnvidoActed = true
		m.EnvidoPot += owed
		m.CurrentBet = a.Amount
		m.LastRaiserSeat = a.Seat
		evs = append(evs, Event{Kind: EvRaised, Seat: a.Seat, Amount: a.Amount, EnvidoCtx: true})

	default:
		return nil, fmt.Errorf("invalid action %v in EnvidoBetting", a.Kind)
	}

	// Check close conditions before advancing seat so we never set m.ActorSeat = 255
	// in the case where the raiser went all-in and all other players have now matched.
	var rp *PlayerState
	if m.LastRaiserSeat != 255 {
		rp = m.Players[m.LastRaiserSeat]
	}
	raiserBroke := rp != nil && rp.Chips == 0
	nextSeat := m.nextEnvidoBettingActiveSeatAfter(a.Seat)

	// Close: orbit returns to raiser (normal case), or raiser is all-in and all
	// chip-holding envido-active players have matched (all-in raiser case).
	if nextSeat == m.LastRaiserSeat || (raiserBroke && allEnvidoBetsMatched(m)) {
		evs = append(evs, m.closeEnvidoBetting()...)
		return evs, nil
	}

	m.ActorSeat = nextSeat
	evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})
	return evs, nil
}

// allEnvidoBetsMatched reports whether every non-folded, non-envido-folded, chip-holding
// player has matched CurrentBet. Used as a safety-net close condition when the raiser
// went all-in and can never be the next actor.
func allEnvidoBetsMatched(m *Match) bool {
	for _, p := range m.Players {
		if p != nil && !p.Folded && !p.EnvidoFolded && p.Chips > 0 && p.BetThisRound != m.CurrentBet {
			return false
		}
	}
	return true
}

// closeEnvidoBetting auto-announces scores, awards the pot, and enters EnvidoReveal.
// The room resumes from EnvidoReveal once the 3-second deadline passes.
func (m *Match) closeEnvidoBetting() []Event {
	var evs []Event
	m.resetBettingRound()
	m.envidoPhase = EnvidoDone
	m.ActorSeat = 255

	// Auto-announce for all non-folded players in SB-relative order.
	_, sbSeat := m.sbSeatOnly()
	n := uint8(len(m.Players))
	for i := uint8(0); i < n; i++ {
		seat := (sbSeat + i) % n
		p := m.Players[seat]
		if p == nil || p.Folded || p.EnvidoFolded {
			continue
		}

		fullHand := m.getPlayerFullHand(seat)
		var score EnvidoScore
		if rules.HasFlor(fullHand, m.Muestra) {
			score = EnvidoScore{Kind: EnvidoKindFlor, Points: rules.FlorScore(fullHand, m.Muestra)}
		} else {
			score = EnvidoScore{Kind: EnvidoKindPoints, Points: rules.Score(fullHand, m.Muestra)}
		}
		m.EnvidoScores[seat] = score
		evs = append(evs, Event{Kind: EvAnnounced, Seat: seat, Score: score})
	}

	evs = append(evs, m.awardEnvidoPot()...)

	m.CState = &EnvidoRevealState{match: m}
	m.StateID = StateEnvidoReveal
	m.Deadline = time.Now().Add(5 * time.Second)

	return evs
}

// ResumeFromEnvido returns to the state that was active before envido opened.
// Called by the room after the announcement delay.
func (m *Match) ResumeFromEnvido() []Event {
	snap := m.preEnvidoSnapshot

	// Restore the truco betting round that was in-flight before envido opened.
	// closeEnvidoBetting() already zeroed these via resetBettingRound(); we
	// overwrite those zeros with the pre-envido snapshot so callers see the
	// correct CurrentBet floor and BetThisRound per player.
	m.CurrentBet = snap.CurrentBet
	m.LastRaiserSeat = snap.LastRaiser
	for i, pl := range m.Players {
		if pl != nil && i < len(snap.BetsBySeat) {
			pl.BetThisRound = snap.BetsBySeat[i]
		}
	}
	m.Stage = snap.Stage

	// Auto-fold players who drained all their chips on envido and committed nothing
	// to the main pot (CommittedThisHand == 0). BetThisRound is the wrong field:
	// it resets between rounds, so a player who called preflop and then raised
	// envido from Playing state would have BetThisRound==0 but CommittedThisHand>0.
	var evs []Event
	for i, pl := range m.Players {
		if pl != nil && !pl.Folded && pl.Chips == 0 && pl.CommittedThisHand == 0 {
			pl.Folded = true
			evs = append(evs, Event{Kind: EvFolded, Seat: uint8(i)})
		}
	}
	if m.activeSeatCount() <= 1 {
		evs = append(evs, m.settle()...)
		return evs
	}

	m.ActorSeat = snap.ActorSeat
	actor := m.Players[m.ActorSeat]
	switch snap.StateID {
	case StatePreFlopBlind, StateMidHandTrucoRaise:
		// Broke players cannot bet; skip them.
		if actor == nil || actor.Folded || actor.Chips == 0 {
			m.ActorSeat = m.nextBettingActiveSeatAfter(m.ActorSeat)
		}
		pf := &PreFlopBlindState{match: m}
		mh := &MidHandTrucoRaiseState{match: m}
		if snap.StateID == StatePreFlopBlind {
			m.CState = pf
		} else {
			m.CState = mh
		}
		m.StateID = snap.StateID
		if m.ActorSeat == 255 {
			// Everyone left went all-in on envido: the truco round has nobody to act.
			if snap.StateID == StatePreFlopBlind {
				evs = append(evs, pf.close(m)...)
			} else {
				evs = append(evs, mh.close(m)...)
			}
		}
	default:
		// Broke players still play their cards; skip only the folded.
		if actor == nil || actor.Folded {
			m.ActorSeat = m.nextActiveSeatAfter(m.ActorSeat)
		}
		m.CState = &PlayingState{match: m}
		m.StateID = StatePlaying
	}

	m.resetDeadline()
	evs = append(evs, Event{Kind: EvPhaseChanged, Stage: m.Stage})
	return evs
}
