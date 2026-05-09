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

	// Advance actor.
	m.ActorSeat = m.nextActiveSeatAfter(a.Seat)
	evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})

	// Close condition:
	// Pre-flop with no raises: close when BB just acted.
	// With raises (any stage): close when orbit returns to last raiser.
	_, bb := m.BlindSeats()
	if m.Stage == PreFlop && a.Seat == bb && m.LastRaiserSeat == 255 {
		evs = append(evs, m.closeTrucoBetting()...)
	} else if m.ActorSeat == m.LastRaiserSeat && m.LastRaiserSeat != 255 {
		evs = append(evs, m.closeTrucoBetting()...)
	}

	return evs, nil
}

// closeTrucoBetting transitions from TrucoBetting to Playing.
func (m *Match) closeTrucoBetting() []Event {
	// For mid-hand raises, the player who interrupted card play resumes acting,
	// regardless of how many re-raises happened in TrucoBetting.
	interrupter := m.OpenRaiserSeat

	m.resetBettingRound()
	m.OpenRaiserSeat = 255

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
	sb, _ = m.BlindSeats()
	return m.Dealer, sb
}
