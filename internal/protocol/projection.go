package protocol

import (
	"encoding/json"
	"time"

	"trucker/internal/game"
)

// Project builds a per-seat Snapshot from m and encodes it as a STATE_UPDATE envelope.
func Project(m *game.Match, seat uint8, events []game.Event) ([]byte, error) {
	env := EnvelopeStateUpdate{
		Type:    "STATE_UPDATE",
		Payload: buildSnapshot(m, seat, events),
	}
	return json.Marshal(env)
}

func buildSnapshot(m *game.Match, seat uint8, events []game.Event) Snapshot {
	snap := Snapshot{
		MatchID:      m.ID,
		Stage:        m.Stage.String(),
		State:        m.CState.StateID().WireName(),
		ActorSeat:    m.ActorSeat,
		Pots:         Pots{Main: m.MainPot, Envido: m.EnvidoPot, EnvidoSettled: m.EnvidoPhase() == game.EnvidoDone},
		Muestra:      m.Muestra,
		WithMuestra:  m.WithMuestra(),
		NoFlor:       m.NoFlor,
		TrickWinners: make([][]int, len(m.TrickBest)),
		WinnerSeat:   m.Winner,
		YourSeat:     seat,
		Seats:        make([]SeatView, len(m.Players)),
		ValidActions: []ActionInfo{},
		Events:       toWireEvents(events, seat),
		SB:           m.SB,
		BB:           m.BB,
		CurrentBet:   m.CurrentBet,
	}

	for i, best := range m.TrickBest {
		for _, s := range best {
			snap.TrickWinners[i] = append(snap.TrickWinners[i], int(s))
		}
	}

	if !m.Deadline.IsZero() {
		snap.Deadline = m.Deadline.Format("2006-01-02T15:04:05Z07:00")
		snap.TurnDuration = int(m.Timeouts[m.CState.StateID()].Seconds())
	}

	if m.BlindRaiseEvery > 0 && !m.NextBlindRaise.IsZero() {
		snap.BlindsRaiseAt = m.NextBlindRaise.Format(time.RFC3339)
	}

	occupiedCount := 0
	sbSeat, bbSeat := m.HandSBSeat(), m.HandBBSeat()

	for i, p := range m.Players {
		if p == nil {
			snap.Seats[i] = SeatView{Index: i, Occupied: false}
			continue
		}
		occupiedCount++

		sv := SeatView{
			Index:           i,
			Occupied:        true,
			Name:            p.Name,
			Chips:           p.Chips,
			Played:          cloneCards(p.Played),
			Folded:          p.Folded,
			EnvidoFolded:    p.EnvidoFolded,
			EnvidoCommitted: p.EnvidoCommitted,
			EnvidoActed:     p.EnvidoActed,
			TrucoActed:      p.BetThisRound >= m.CurrentBet && m.CurrentBet > 0,
			BetThisRound:    p.BetThisRound,
			Away:            p.Away(),
			Left:            p.Left,
			IsActing:        m.ActorSeat == uint8(i),
			IsDealer:        m.Dealer == uint8(i),
			IsSB:            sbSeat == uint8(i),
			IsBB:            bbSeat == uint8(i),
		}

		if uint8(i) == seat {
			sv.Hand = cloneCards(p.Hand)
			if score := m.HandEnvido(seat); score.Kind != game.EnvidoKindUndeclared {
				snap.YourEnvido = &score
			}
		} else {
			sv.HandCount = len(p.Hand)
		}
		snap.Seats[i] = sv
	}

	// Calculate valid actions if the player is seated
	if int(seat) < len(m.Players) && m.Players[seat] != nil {
		kinds := m.CState.ValidActions(m, int(seat))
		snap.ValidActions = buildActionInfos(m, int(seat), kinds)
	} else if seat == 255 && m.StateID != game.StateEnd {
		// Spectators can sit if there's an empty seat
		for _, p := range m.Players {
			if p == nil {
				snap.ValidActions = append(snap.ValidActions, ActionInfo{
					Kind:  "sit",
					Label: "Sit Down",
				})
				break
			}
		}
	}

	return snap
}

func buildActionInfos(m *game.Match, seat int, kinds []game.ActionKind) []ActionInfo {
	out := make([]ActionInfo, 0, len(kinds))
	for _, k := range kinds {
		info := ActionInfo{
			Kind:  ActionKindString(k),
			Label: actionLabel(k),
		}
		if p := raisePayload(m, seat, k); p != nil {
			info.Payload = p
		}
		out = append(out, info)
	}
	return out
}

func raisePayload(m *game.Match, seat int, k game.ActionKind) json.RawMessage {
	p := m.Players[seat]
	if p == nil {
		return nil
	}
	var min, max int
	switch k {
	case game.Raise:
		min = m.CurrentBet + m.BB
		max = p.Chips + p.BetThisRound
	case game.RaiseTruco:
		// CurrentBet and BetThisRound are both 0 after the previous betting round
		// closed; min is one BB, max is all the player's chips.
		min = m.BB
		max = p.Chips
	case game.RaiseEnvido:
		// Envido has not opened yet; BetThisRound still reflects the truco context.
		// After openEnvido resets, the player's effective credit is EnvidoBlind.
		min = m.BB
		max = p.Chips + p.EnvidoBlind
	default:
		return nil
	}
	if min > max {
		min = max
	}
	b, _ := json.Marshal(RaisePayload{Min: min, Max: max})
	return b
}

func actionLabel(k game.ActionKind) string {
	switch k {
	case game.PlayCard:
		return "Play"
	case game.Check:
		return "Check"
	case game.Call:
		return "Call"
	case game.Raise:
		return "Raise"
	case game.Fold:
		return "Fold"
	case game.RaiseTruco:
		return "Truco"
	case game.RaiseEnvido:
		return "Envido"
	case game.Sit:
		return "Sit Down"
	default:
		return "Action"
	}
}

func toWireEvents(events []game.Event, _ uint8) []WireEvent {
	out := make([]WireEvent, 0, len(events))
	for _, ev := range events {
		we := WireEvent{
			Kind:    eventKindString(ev.Kind),
			Seat:    ev.Seat,
			Amount:  ev.Amount,
			Envido:  ev.EnvidoCtx,
			Refund:  ev.Refund,
		}
		for _, w := range ev.Winners {
			we.Winners = append(we.Winners, int(w))
		}
		if ev.Score.Kind != game.EnvidoKindUndeclared {
			score := ev.Score
			we.Score = &score
		}
		if ev.Kind == game.EvPhaseChanged {
			we.Stage = ev.Stage.String()
		}
		if ev.Kind == game.EvCardPlayed || ev.Kind == game.EvMuestraRevealed {
			we.Card = ev.Card
		}
		if ev.Kind == game.EvEnvidoReveal {
			we.Cards = cloneCards(ev.Cards)
		}
		out = append(out, we)
	}
	return out
}

func cloneCards(cards []game.Card) []game.Card {
	if len(cards) == 0 {
		return []game.Card{}
	}
	out := make([]game.Card, len(cards))
	copy(out, cards)
	return out
}
