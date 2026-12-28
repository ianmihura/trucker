package game

import "fmt"

// validActionsForTrucoBet computes the legal actions for the actor during any
// truco-betting orbit (pre-flop blind round or mid-hand raise). Both
// PreFlopBlindState and MidHandTrucoRaiseState delegate to this so the
// affordances stay identical regardless of which sub-state is live.
func validActionsForTrucoBet(m *Match, seat int) []ActionKind {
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
	if m.canOpenEnvido(seat) {
		actions = append(actions, RaiseEnvido)
	}
	return actions
}

// applyTrucoBetCommon executes the shared chip movement / fold handling for a
// truco-betting action. It returns (events, settled, closeReady, error).
//
//   - settled    : the hand was resolved (walkover or early-win fold) and the
//                  caller MUST return immediately with the supplied events.
//   - closeReady : the betting round is complete. The caller is responsible
//                  for invoking its own state-specific close routine.
//   - error      : the action was invalid; caller returns it unchanged.
//
// The pre-flop and mid-hand close conditions diverge, so the actual close is
// done by the calling state rather than here.
func applyTrucoBetCommon(m *Match, a Action) (evs []Event, settled bool, closeReady bool, err error) {
	if a.Seat != m.ActorSeat {
		return nil, false, false, fmt.Errorf("no es tu turno: asiento %d, juega el %d", a.Seat, m.ActorSeat)
	}
	p := m.Players[a.Seat]
	if p.Folded {
		return nil, false, false, fmt.Errorf("el asiento %d ya no juega esta ronda", a.Seat)
	}

	switch a.Kind {
	case RaiseEnvido:
		if m.EnvidoPhase() != EnvidoAvailable {
			return nil, false, false, fmt.Errorf("el envido está cerrado")
		}
		if a.Amount < m.BB {
			return nil, false, false, fmt.Errorf("el envido tiene que ser de al menos 1 BB ($%d)", m.BB)
		}
		evs, err = m.openEnvido(a)
		// openEnvido performs its own state transition; treat as "settled"
		// from the caller's perspective so it returns immediately.
		return evs, true, false, err

	case Fold:
		m.foldTruco(p)
		evs = append(evs, Event{Kind: EvFolded, Seat: a.Seat})
		if m.activeSeatCount() == 1 {
			evs = append(evs, m.endTruco()...)
			return evs, true, false, nil
		}
		if m.earlyWinDecidedByFolds() {
			evs = append(evs, m.settle()...)
			return evs, true, false, nil
		}

	case Check:
		owed := m.CurrentBet - p.BetThisRound
		if owed > 0 {
			return nil, false, false, fmt.Errorf("no podés pasar: tenés que querer $%d", owed)
		}
		evs = append(evs, Event{Kind: EvChecked, Seat: a.Seat})

	case Call:
		owed := m.CurrentBet - p.BetThisRound
		if owed <= 0 {
			return nil, false, false, fmt.Errorf("no hay apuesta para querer: podés pasar")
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
			return nil, false, false, fmt.Errorf("tenés que subir la apuesta de $%d", m.CurrentBet)
		}
		owed := a.Amount - p.BetThisRound
		if p.Chips < owed {
			return nil, false, false, fmt.Errorf("no te alcanzan las fichas")
		}
		p.Chips -= owed
		p.BetThisRound += owed
		p.CommittedThisHand += owed
		m.MainPot += owed
		m.CurrentBet = a.Amount
		m.LastRaiserSeat = a.Seat
		evs = append(evs, Event{Kind: EvRaised, Seat: a.Seat, Amount: a.Amount})

	default:
		return nil, false, false, fmt.Errorf("jugada inválida: %v", a.Kind)
	}

	// Advance actor, skipping 0-chip all-ins who cannot bet.
	m.ActorSeat = m.nextBettingActiveSeatAfter(a.Seat)
	evs = append(evs, Event{Kind: EvTurnAdvanced, Seat: m.ActorSeat})
	return evs, false, true, nil
}

// endTruco ends the hand when one truco player is left. An envido pot that waits
// for the muestra is played first; ResumeFromEnvido settles after it.
func (m *Match) endTruco() []Event {
	if m.envidoPhase == EnvidoCarried {
		return (&PreFlopBlindState{match: m}).close(m)
	}
	return m.settle()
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

func (m *Match) sbSeatOnly() (dealer, sb uint8) {
	return m.Dealer, m.handSBSeat
}

// IsTrucoBetting reports whether the runtime FSM is in either of the two
// truco-betting sub-states (pre-flop blind round or mid-hand raise orbit).
// Useful for tests and any consumer that legitimately wants to treat both
// as a single conceptual phase.
func IsTrucoBetting(m *Match) bool {
	return m.StateID == StatePreFlopBlind || m.StateID == StateMidHandTrucoRaise
}
