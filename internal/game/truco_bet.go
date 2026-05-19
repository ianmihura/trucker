package game

import "fmt"

// TrucoBettingState handles check/call/raise/fold on the main pot.
// It is used both for the pre-flop blind round and for mid-hand truco raises.
type TrucoBettingState struct{ match *Match }

func (s *TrucoBettingState) StateID() StateID { return StateTrucoBetting }

func (s *TrucoBettingState) ValidActions(m *Match, seat int) []ActionKind {
	if uint8(seat) != m.ActorSeat {
		return nil
	}
	p := m.Players[seat]
	if p.Folded {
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
	if p.Chips > owed {
		actions = append(actions, Raise)
	}
	if m.AskEnvidoOpen {
		actions = append(actions, RaiseEnvido)
	}
	return actions
}

func (s *TrucoBettingState) Apply(m *Match, a Action) ([]Event, error) {
	if a.Seat != m.ActorSeat {
		return nil, fmt.Errorf("not your turn: seat %d, actor %d", a.Seat, m.ActorSeat)
	}
	p := m.Players[a.Seat]
	if p.Folded {
		return nil, fmt.Errorf("seat %d is folded", a.Seat)
	}

	var evs []Event

	switch a.Kind {
	case RaiseEnvido:
		if !m.AskEnvidoOpen {
			return nil, fmt.Errorf("envido betting is closed")
		}
		if a.Amount < m.BB {
			return nil, fmt.Errorf("envido raise must be at least BB (%d)", m.BB)
		}
		return m.openEnvido(a)

	case Fold:
		p.Folded = true
		evs = append(evs, Event{Kind: EvFolded, Seat: a.Seat})
		if m.activeSeatCount() == 1 {
			evs = append(evs, m.settle()...)
			return evs, nil
		}
		// A mid-hand fold can retroactively change the effective winners of
		// already-resolved tricks. If the new fold state means one seat now
		// holds both trick 1 and trick 2, settle immediately instead of
		// dragging the hand on through extra raises and trick 3.
		if m.earlyWinDecidedByFolds() {
			evs = append(evs, m.settle()...)
			return evs, nil
		}

	case Check:
		owed := m.CurrentBet - p.BetThisRound
		if owed > 0 {
			return nil, fmt.Errorf("cannot check: must call %d", owed)
		}
		evs = append(evs, Event{Kind: EvChecked, Seat: a.Seat})

	case Call:
		owed := m.CurrentBet - p.BetThisRound
		if owed <= 0 {
			return nil, fmt.Errorf("nothing to call; use check")
		}
		actual := owed
		if p.Chips < actual {
			actual = p.Chips // all-in
		}
		p.Chips -= actual
		p.BetThisRound += actual
		p.CommittedThisHand += actual
		m.MainPot += actual
		evs = append(evs, Event{Kind: EvCalled, Seat: a.Seat, Amount: actual})

	case Raise:
		if a.Amount <= m.CurrentBet {
			return nil, fmt.Errorf("raise must exceed current bet %d", m.CurrentBet)
		}
		owed := a.Amount - p.BetThisRound
		if p.Chips < owed {
			return nil, fmt.Errorf("not enough chips")
		}
		p.Chips -= owed
		p.BetThisRound += owed
		p.CommittedThisHand += owed
		m.MainPot += owed
		m.CurrentBet = a.Amount
		m.LastRaiserSeat = a.Seat
		evs = append(evs, Event{Kind: EvRaised, Seat: a.Seat, Amount: a.Amount})

	default:
		return nil, fmt.Errorf("invalid action %v in TrucoBetting", a.Kind)
	}

	// Mark actor as having acted in this orbit.
	p.TrucoActed = true
	// A raise restarts the orbit: all other players must act again.
	if a.Kind == Raise {
		for i, pl := range m.Players {
			if pl != nil && uint8(i) != a.Seat {
				pl.TrucoActed = false
			}
		}
	}

	// Advance actor, skipping 0-chip all-ins who cannot bet.
	m.ActorSeat = m.nextBettingActiveSeatAfter(a.Seat)
	evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})

	// Close condition A: pre-flop, no voluntary raise — close when the BB
	// (frozen at StartHand) acts last. We use m.handBBSeat rather than a
	// live BlindSeats() call so that bots sitting mid-hand cannot shift the
	// BB seat and strand the orbit in an infinite checking loop.
	if m.Stage == PreFlop && a.Seat == m.handBBSeat && m.LastRaiserSeat == 255 {
		evs = append(evs, m.closeTrucoBetting()...)
		return evs, nil
	}

	// Close condition B: a voluntary raise was made — close when the orbit
	// returns to the raiser.
	if m.ActorSeat == m.LastRaiserSeat && m.LastRaiserSeat != 255 {
		evs = append(evs, m.closeTrucoBetting()...)
		return evs, nil
	}

	// Close condition C (safety net): fires when the frozen BB seat is not an
	// active, chip-holding player (folded, spectator, or went all-in on the blind).
	// In that case condition A can never fire, so we close once every remaining
	// chip-holding player has matched CurrentBet.
	bbp := m.Players[m.handBBSeat]
	bbIsActive := m.handBBSeat != 255 && bbp != nil && !bbp.Folded && bbp.Chips > 0
	if m.Stage == PreFlop && m.LastRaiserSeat == 255 && !bbIsActive && allActiveBetsMatched(m) {
		evs = append(evs, m.closeTrucoBetting()...)
		return evs, nil
	}

	// Close condition D: the raiser went all-in and can never be the actor again,
	// so the orbit cannot return to trigger condition B. Close once all chip-holding
	// active players have matched the raise.
	if m.LastRaiserSeat != 255 && m.Players[m.LastRaiserSeat] != nil && m.Players[m.LastRaiserSeat].Chips == 0 && allActiveBetsMatched(m) {
		evs = append(evs, m.closeTrucoBetting()...)
		return evs, nil
	}

	return evs, nil
}

// closeTrucoBetting transitions from TrucoBetting to Playing.
func (m *Match) closeTrucoBetting() []Event {
	// For mid-hand raises, the player who interrupted card play resumes acting,
	// regardless of how many re-raises happened in TrucoBetting.
	interrupter := m.OpenRaiserSeat

	m.resetBettingRound()

	if m.Stage == PreFlop {
		m.ActorSeat = m.postFlopFirstActor()
		m.Stage = Hand1
	} else {
		// The interrupter resumes their turn after betting closes.
		m.ActorSeat = interrupter
		if m.Players[m.ActorSeat] == nil || m.Players[m.ActorSeat].Folded {
			m.ActorSeat = m.nextActiveSeatAfter(m.ActorSeat)
		}
	}

	m.CState = &PlayingState{match: m}
	m.StateID = StatePlaying

	return []Event{{Kind: EvPhaseChanged, Stage: m.Stage}}
}

func (m *Match) sbSeatOnly() (dealer, sb uint8) {
	return m.Dealer, m.handSBSeat
}

// allActiveBetsMatched reports whether every non-folded, seated player has
// matched CurrentBet. Used as a safety-net close condition for pre-flop
// betting when the canonical BB seat is folded or occupied by a spectator
// (e.g. a bot that sat after the hand started).
func allActiveBetsMatched(m *Match) bool {
	for _, p := range m.Players {
		// 0-chip players are all-in for whatever they've already committed;
		// they cannot match a higher bet and must not block the close condition.
		if p != nil && !p.Folded && p.Chips > 0 && p.BetThisRound != m.CurrentBet {
			return false
		}
	}
	return true
}
