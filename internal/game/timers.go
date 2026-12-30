package game

import (
	"time"
	"trucker/internal/game/rules"
)

func (m *Match) resetDeadline() {
	dur, ok := m.Timeouts[m.StateID]
	if !ok {
		dur = 30 * time.Second
	}
	m.Deadline = time.Now().Add(dur)
}

// TickEnvidoReveal is called periodically. If the match is in EnvidoReveal and the
// deadline has passed, it calls ResumeFromEnvido and returns the resulting events.
func (m *Match) TickEnvidoReveal() ([]Event, bool) {
	// settle leaves StateID as is, so a hand that ended on the reveal must not resume again.
	if m.StateID != StateEnvidoReveal || m.Stage == Settled {
		return nil, false
	}
	if time.Now().Before(m.Deadline) {
		return nil, false
	}
	return m.ResumeFromEnvido(), true
}

// CheckTimers is called periodically. It dispatches an auto-action for the current
// actor if the deadline has passed, or at once if the actor is away or left.
func (m *Match) CheckTimers() []Event {
	if m.Deadline.IsZero() || m.StateID == StateWaiting || m.Stage == Settled || m.ActorSeat == 255 {
		return nil
	}

	p := m.Players[m.ActorSeat]
	if p == nil {
		return nil
	}
	gone := p.Left || p.Away()
	if !gone {
		if time.Now().Before(m.Deadline) {
			return nil
		}
		m.emit(Event{Kind: EvTurnTimedOut, Seat: m.ActorSeat})
	}

	var a Action
	a.Seat = m.ActorSeat

	switch {
	case p.Left && m.StateID != StateEnvidoBetting:
		a.Kind = Fold

	case m.StateID == StatePlaying:
		// Auto-play lowest card.
		card := m.lowestCardInHand(m.ActorSeat)
		if card == nil {
			// Should not happen if it's their turn in Playing.
			return nil
		}
		a.Kind = PlayCard
		a.Card = card

	case IsTrucoBetting(m) || m.StateID == StateEnvidoBetting:
		// Auto-fold if they owe chips, else auto-check.
		if m.CurrentBet > p.BetThisRound {
			a.Kind = Fold
		} else {
			a.Kind = Check
		}

	default:
		// No auto-action defined for other states (e.g. End).
		return nil
	}

	// Apply the auto-action.
	evs, err := m.Apply(a)
	if err != nil {
		// Log error but don't panic; just clear deadline.
		m.Deadline = time.Time{}
		return nil
	}

	if gone {
		return evs
	}
	// Prepend a TurnTimedOut event so the UI knows why this happened.
	return append([]Event{{Kind: EvTurnTimedOut, Seat: uint8(a.Seat)}}, evs...)
}

func (m *Match) lowestCardInHand(seat uint8) *Card {
	p := m.Players[seat]
	if p == nil || len(p.Hand) == 0 {
		return nil
	}
	// Copy value, not pointer — returning &p.Hand[i] would alias the slice
	// backing array and corrupt the card after applyPlayCard shifts elements.
	lowest := p.Hand[0]
	for i := 1; i < len(p.Hand); i++ {
		if rules.Beats(m.transformCard(lowest), m.transformCard(p.Hand[i])) {
			lowest = p.Hand[i]
		}
	}
	return &lowest
}
