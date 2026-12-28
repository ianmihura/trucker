package game

// MidHandTrucoRaiseState handles a truco raise that interrupts card play.
//
// Entered exclusively from PlayingState.applyRaiseTruco, which sets
// m.OpenRaiserSeat and m.LastRaiserSeat to the interrupter's seat before
// constructing this state. As a result the round can never be entered
// without an outstanding raise: the no-raise close branch that
// PreFlopBlindState needs is structurally unreachable here.
//
// The orbit closes when every chip-holding active player has matched
// CurrentBet. On close the actor becomes OpenRaiserSeat (the interrupter
// resumes card play, regardless of how many re-raises happened), Stage
// stays as it was (no PreFlop -> Hand1 advance), and the FSM transitions
// to PlayingState. No EvPhaseChanged is emitted because the phase did
// not actually change.
type MidHandTrucoRaiseState struct{ match *Match }

func (s *MidHandTrucoRaiseState) StateID() StateID { return StateMidHandTrucoRaise }

func (s *MidHandTrucoRaiseState) ValidActions(m *Match, seat int) []ActionKind {
	return validActionsForTrucoBet(m, seat)
}

func (s *MidHandTrucoRaiseState) Apply(m *Match, a Action) ([]Event, error) {
	evs, settled, closeReady, err := applyTrucoBetCommon(m, a)
	if err != nil {
		return nil, err
	}
	if settled {
		return evs, nil
	}
	if closeReady && s.bettingRoundClosed(m, a.Seat) {
		evs = append(evs, s.close(m)...)
	}
	return evs, nil
}

// bettingRoundClosed reports whether the mid-hand raise orbit is complete. The
// state is only entered with an outstanding raise, so matched bets mean that
// everyone has answered it.
func (s *MidHandTrucoRaiseState) bettingRoundClosed(m *Match, _ uint8) bool {
	return allActiveBetsMatched(m)
}

// close transitions from MidHandTrucoRaise back to Playing. The player who
// interrupted card play resumes acting, regardless of how many re-raises
// happened during the orbit.
func (s *MidHandTrucoRaiseState) close(m *Match) []Event {
	interrupter := m.OpenRaiserSeat
	m.resetBettingRound()
	m.ActorSeat = interrupter
	if m.Players[m.ActorSeat] == nil || m.Players[m.ActorSeat].Folded {
		m.ActorSeat = m.nextActiveSeatAfter(m.ActorSeat)
	}
	m.CState = &PlayingState{match: m}
	m.StateID = StatePlaying
	// The interrupter may fold to a re-raise as the only one left to play.
	if tIdx := m.currentTrickIndex(); m.trickComplete(tIdx) {
		return m.resolveTrick(tIdx)
	}
	// Emit EvPhaseChanged even though Stage is unchanged: the original
	// closeTrucoBetting always emitted it on mid-hand close to signal that
	// the betting orbit has ended and card play has resumed. The frontend
	// listens for this transition to redraw the UI.
	return []Event{{Kind: EvPhaseChanged, Stage: m.Stage}}
}
