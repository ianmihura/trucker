package game

import (
	"fmt"
	"time"
	"trucker/internal/game/rules"
)

// EnvidoPhase tracks where the envido side-pot is in its lifecycle this hand.
type EnvidoPhase uint8

const (
	EnvidoAvailable EnvidoPhase = iota // can still be opened
	EnvidoOpen                         // betting in progress
	EnvidoCarried                      // bets settled, waiting for the muestra to play the last round
	EnvidoDone                         // resolved (scored, walked over, or window closed)
)

// EnvidoPhase returns the current envido lifecycle state.
func (m *Match) EnvidoPhase() EnvidoPhase { return m.envidoPhase }

// EnvidoBettingState handles check/call/raise/fold on the envido side pot.
// A player opens it during PreFlop or trick 1. With a muestra, a pot opened
// PreFlop has a second round once the muestra is revealed.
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
	if p.EnvidoFolded {
		return nil
	}
	if p.Chips == 0 {
		return nil
	}
	var actions []ActionKind
	if m.CurrentBet > 0 {
		actions = append(actions, Fold)
	}
	owed := m.CurrentBet - p.BetThisRound
	if owed <= 0 {
		actions = append(actions, Check)
	} else {
		actions = append(actions, Call)
	}
	if p.Chips >= owed+m.BB && m.nextEnvidoBettingActiveSeatAfter(uint8(seat)) != uint8(seat) {
		actions = append(actions, Raise)
	}
	return actions
}

func (s *EnvidoBettingState) Apply(m *Match, a Action) ([]Event, error) {
	if a.Seat != m.ActorSeat {
		return nil, fmt.Errorf("no es tu turno")
	}
	p := m.Players[a.Seat]
	if p.EnvidoFolded {
		return nil, fmt.Errorf("el asiento %d ya no juega el envido", a.Seat)
	}

	var evs []Event

	switch a.Kind {
	case Fold:
		if m.CurrentBet == 0 {
			// The round of checks closes on its first actor, so nobody may leave it.
			return nil, fmt.Errorf("no hay apuesta para querer: podés pasar")
		}
		// EnvidoFolded: player exits the envido pot only; they keep playing truco.
		p.EnvidoFolded = true
		p.EnvidoActed = true
		evs = append(evs, Event{Kind: EvFolded, Seat: a.Seat, EnvidoCtx: true})

		// If all-but-one folded from envido, refund pot to the last remaining envido player.
		// Do NOT set m.envidoWinnerSeat here — the winner took the pot without announcing,
		// so no end-of-hand card reveal should fire.
		if m.envidoActiveSeatCount() <= 1 {
			evs = append(evs, m.awardEnvidoWalkover()...)
			return evs, nil
		}

	case Check:
		owed := m.CurrentBet - p.BetThisRound
		if owed > 0 {
			return nil, fmt.Errorf("no podés pasar: tenés que querer $%d", owed)
		}
		p.EnvidoActed = true
		evs = append(evs, Event{Kind: EvChecked, Seat: a.Seat, EnvidoCtx: true})

	case Call:
		owed := m.CurrentBet - p.BetThisRound
		if owed <= 0 {
			return nil, fmt.Errorf("no hay apuesta para querer: podés pasar")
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
			return nil, fmt.Errorf("el envido tiene que ser de al menos $%d (apuesta de $%d + 1 BB de $%d)", m.CurrentBet+m.BB, m.CurrentBet, m.BB)
		}
		owed := a.Amount - p.BetThisRound
		if p.Chips < owed {
			return nil, fmt.Errorf("no te alcanzan las fichas")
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
		return nil, fmt.Errorf("jugada inválida: %v", a.Kind)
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

// allEnvidoBetsMatched reports whether every non-envido-folded, chip-holding
// player has matched CurrentBet. Used as a safety-net close condition when the raiser
// went all-in and can never be the next actor.
func allEnvidoBetsMatched(m *Match) bool {
	for _, p := range m.Players {
		if p != nil && !p.EnvidoFolded && p.Chips > 0 && p.BetThisRound != m.CurrentBet {
			return false
		}
	}
	return true
}

// awardEnvidoWalkover pays the pot to the only envido player left. Nobody declares points.
func (m *Match) awardEnvidoWalkover() []Event {
	var evs []Event
	for i, p := range m.Players {
		if p != nil && !p.EnvidoFolded {
			p.Chips += m.EnvidoPot
			evs = append(evs, Event{Kind: EvPotAwarded, Seat: uint8(i), Amount: m.EnvidoPot, EnvidoCtx: true})
			m.EnvidoPot = 0
			break
		}
	}
	m.envidoPhase = EnvidoDone
	return append(evs, m.ResumeFromEnvido()...)
}

// openLastEnvidoRound plays the envido round that follows the muestra. SB acts
// first and may check. A lone player with chips still gets a turn to see the muestra.
func (m *Match) openLastEnvidoRound() []Event {
	m.saveBettingRound()
	m.envidoPhase = EnvidoOpen

	n := uint8(len(m.Players))
	first := m.nextEnvidoBettingActiveSeatAfter((m.handSBSeat + n - 1) % n)
	if first == 255 {
		return m.closeEnvidoBetting() // everyone is all-in
	}
	m.ActorSeat = first
	m.LastRaiserSeat = first // a round of checks closes when the turn returns here
	m.CState = &EnvidoBettingState{match: m, returnTo: StatePlaying}
	m.StateID = StateEnvidoBetting
	return []Event{{Kind: EvTurnAdvanced, Seat: first}}
}

// closeEnvidoBetting auto-announces scores, awards the pot, and enters EnvidoReveal.
// While the muestra is hidden, it carries the pot instead and truco betting resumes.
// The room resumes from EnvidoReveal once the 3-second deadline passes.
func (m *Match) closeEnvidoBetting() []Event {
	// Players who were all-in on truco before envido opened never bet in it.
	for _, p := range m.Players {
		if p != nil && p.EnvidoCommitted == 0 {
			p.EnvidoFolded = true
		}
	}
	if m.envidoActiveSeatCount() <= 1 {
		return m.awardEnvidoWalkover()
	}
	if m.withMuestra && m.Muestra == nil {
		m.envidoPhase = EnvidoCarried
		return m.ResumeFromEnvido()
	}

	var evs []Event
	m.resetBettingRound()
	m.envidoPhase = EnvidoDone
	m.ActorSeat = 255

	// Auto-announce for all envido players in SB-relative order.
	_, sbSeat := m.sbSeatOnly()
	n := uint8(len(m.Players))
	for i := uint8(0); i < n; i++ {
		seat := (sbSeat + i) % n
		p := m.Players[seat]
		if p == nil || p.EnvidoFolded {
			continue
		}

		score := m.HandEnvido(seat)
		m.EnvidoScores[seat] = score
		evs = append(evs, Event{Kind: EvAnnounced, Seat: seat, Score: score})
	}

	evs = append(evs, m.awardEnvidoPot()...)

	m.CState = &EnvidoRevealState{match: m}
	m.StateID = StateEnvidoReveal
	m.Deadline = time.Now().Add(5 * time.Second)

	return evs
}

// HandEnvido scores the three cards dealt to seat, with the muestra once it is revealed.
func (m *Match) HandEnvido(seat uint8) EnvidoScore {
	hand := m.getPlayerFullHand(seat)
	if len(hand) == 0 {
		return EnvidoUndeclared
	}
	if !m.NoFlor && rules.HasFlor(hand, m.Muestra) {
		return EnvidoScore{Kind: EnvidoKindFlor, Points: rules.FlorScore(hand, m.Muestra)}
	}
	return EnvidoScore{Kind: EnvidoKindPoints, Points: rules.Score(hand, m.Muestra)}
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
	m.markTricks()
	if m.activeSeatCount() <= 1 {
		evs = append(evs, m.endTruco()...)
		m.resetDeadline()
		return evs
	}

	m.ActorSeat = snap.ActorSeat
	actor := m.Players[m.ActorSeat]
	switch snap.StateID {
	case StatePreFlopBlind, StateMidHandTrucoRaise:
		pf := &PreFlopBlindState{match: m}
		mh := &MidHandTrucoRaiseState{match: m}
		closed, closeRound := pf.bettingRoundClosed, pf.close
		if snap.StateID == StatePreFlopBlind {
			m.CState = pf
		} else {
			m.CState = mh
			closed, closeRound = mh.bettingRoundClosed, mh.close
		}
		m.StateID = snap.StateID
		// Broke players cannot bet. Skip them, unless theirs was the last turn of the round.
		if actor == nil || actor.Folded || actor.Chips == 0 {
			done := closed(m, m.ActorSeat)
			m.ActorSeat = m.nextBettingActiveSeatAfter(m.ActorSeat)
			if done || m.ActorSeat == 255 {
				evs = append(evs, closeRound(m)...)
				m.resetDeadline()
				return evs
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
