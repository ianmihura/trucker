package game

// PreFlopBlindState is the forced-bet round that opens every hand.
//
// It runs after blinds are posted but before any cards are played. The orbit
// closes when:
//   - The big-blind acts without raising (the canonical no-raise close), or
//   - The BB seat is inactive (folded / 0-chip / vacated) and all chip-holding
//     actives have matched CurrentBet, or
//   - A voluntary raise occurred and the orbit returns to the raiser, or the
//     raiser broke (all-in).
//
// On close the actor becomes the post-flop first actor (frozen hand SB),
// stage advances PreFlop -> Hand1, and the FSM transitions to PlayingState.
type PreFlopBlindState struct{ match *Match }

func (s *PreFlopBlindState) StateID() StateID { return StatePreFlopBlind }

func (s *PreFlopBlindState) ValidActions(m *Match, seat int) []ActionKind {
	return validActionsForTrucoBet(m, seat)
}

func (s *PreFlopBlindState) Apply(m *Match, a Action) ([]Event, error) {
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

// bettingRoundClosed reports whether the pre-flop blind orbit is complete.
// Pre-flop has its own close condition: when no voluntary raise occurred,
// the round closes once the BB acts (or BB is inactive and everyone matched).
// With a raise, closes when orbit returns to the raiser (or the raiser broke).
func (s *PreFlopBlindState) bettingRoundClosed(m *Match, actorSeat uint8) bool {
	if !allActiveBetsMatched(m) {
		return false
	}
	if m.LastRaiserSeat == 255 {
		// Close at BB. If BB is inactive (all-in from blind or folded), close immediately.
		bbp := m.Players[m.handBBSeat]
		bbActive := m.handBBSeat != 255 && bbp != nil && !bbp.Folded && bbp.Chips > 0
		return !bbActive || actorSeat == m.handBBSeat
	}
	// Raise: closes when orbit returns to raiser, or raiser went all-in.
	raiserBroke := m.Players[m.LastRaiserSeat] != nil && m.Players[m.LastRaiserSeat].Chips == 0
	return raiserBroke || m.nextBettingActiveSeatAfter(actorSeat) == m.LastRaiserSeat
}

// close transitions from PreFlopBlind to Playing for trick 1.
func (s *PreFlopBlindState) close(m *Match) []Event {
	m.resetBettingRound()
	m.ActorSeat = m.postFlopFirstActor()
	m.Stage = Hand1
	m.CState = &PlayingState{match: m}
	m.StateID = StatePlaying
	return []Event{{Kind: EvPhaseChanged, Stage: m.Stage}}
}
