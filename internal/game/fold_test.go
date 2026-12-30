package game

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"
)

// stored is what the database gives back for the events.
func stored(t *testing.T, events []Event) []Event {
	t.Helper()
	out := make([]Event, len(events))
	for i, e := range events {
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &out[i]); err != nil {
			t.Fatal(err)
		}
		if out[i].Kind, err = ParseEventKind(e.Kind.String()); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// comparable drops what the log does not hold.
func comparable(m *Match) Match {
	c := *m
	c.CState, c.rng, c.unsaved, c.Timeouts, c.Deadline = nil, nil, nil, nil, time.Time{}
	c.NextBlindRaise = time.Unix(0, 0)
	if !m.NextBlindRaise.IsZero() {
		c.NextBlindRaise = time.Unix(0, m.NextBlindRaise.UnixNano())
	}
	return c
}

func assertSame(t *testing.T, live, folded *Match) {
	t.Helper()
	if live.CState.StateID() != live.StateID || folded.CState.StateID() != live.StateID {
		t.Fatalf("states: live %v/%v, folded %v", live.CState.StateID(), live.StateID, folded.CState.StateID())
	}
	a, b := comparable(live), comparable(folded)
	if reflect.DeepEqual(a, b) {
		return
	}
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	for i := range va.NumField() {
		if fa, fb := fmt.Sprintf("%+v", va.Field(i)), fmt.Sprintf("%+v", vb.Field(i)); fa != fb {
			t.Errorf("%s: live %s, folded %s", va.Type().Field(i).Name, fa, fb)
		}
	}
	for i := range a.Players {
		if !reflect.DeepEqual(a.Players[i], b.Players[i]) {
			t.Errorf("seat %d: live %+v, folded %+v", i, a.Players[i], b.Players[i])
		}
	}
	t.Fatal("the log does not rebuild the match")
}

// randomStep does one thing that can happen in a room.
func randomStep(m *Match, rng *rand.Rand) {
	id := fmt.Sprintf("p%d", rng.IntN(8))
	switch n := rng.IntN(100); {
	case n < 2:
		m.Leave(id)
		return
	case n < 4:
		m.Back(id)
		return
	case n < 6:
		m.Configure(Settings{Seats: 2 + rng.IntN(5), SB: 5 * (1 + rng.IntN(2)), BB: 20, Stack: 100 + rng.IntN(300),
			BlindRaiseEvery: time.Duration(rng.IntN(2)) * time.Minute, WithMuestra: m.withMuestra, NoFlor: m.NoFlor})
		return
	case n < 14:
		m.Apply(Action{Kind: Sit, Seat: Seat(rng.IntN(6)), PlayerID: id, PlayerName: "P " + id})
		return
	case n < 20:
		m.Deadline = time.Now().Add(-time.Second)
		m.CheckTimers()
		return
	}
	switch {
	case m.StateID == StateEnd:
		m.Restart()
	case m.StateID == StateWaiting:
	case m.Stage == Settled:
		if rng.IntN(3) == 0 && !m.NextBlindRaise.IsZero() {
			// The live clock ran out. The next hand logs the new time.
			m.NextBlindRaise = time.Now().Add(-time.Second)
		}
		m.StartHand()
	case m.StateID == StateEnvidoReveal:
		m.Deadline = time.Now().Add(-time.Second)
		m.TickEnvidoReveal()
	default:
		if !m.ActorSeat.OK {
			return
		}
		seat := m.ActorSeat.Seat
		kinds := m.CState.ValidActions(m, seat)
		if len(kinds) == 0 {
			return
		}
		a := Action{Kind: kinds[rng.IntN(len(kinds))], Seat: seat}
		if a.Kind == Fold && rng.IntN(3) > 0 {
			a.Kind = kinds[len(kinds)-1]
		}
		p := m.Players[seat]
		switch a.Kind {
		case PlayCard:
			a.Card = &p.Hand[rng.IntN(len(p.Hand))]
		case Raise, RaiseTruco:
			a.Amount = m.CurrentBet + m.BB + rng.IntN(60)
			if rng.IntN(4) == 0 {
				a.Amount = p.Chips + p.BetThisRound
			}
		case RaiseEnvido:
			a.Amount = m.BB + rng.IntN(60)
			if rng.IntN(4) == 0 {
				a.Amount = p.Chips + p.EnvidoBlind
			}
		}
		m.Apply(a)
	}
}

// TestLogRebuildsMatch plays random games. After each step the stored events
// must give the same match as the live one.
func TestLogRebuildsMatch(t *testing.T) {
	seen := map[EventKind]bool{}
	for seed := range uint64(100) {
		rng := rand.New(rand.NewPCG(seed, 1))
		live := NewMatch(nil, 0, 0, 0, false, rand.New(rand.NewPCG(seed, 2)))
		live.Configure(Settings{Seats: 6, SB: 10, BB: 20, Stack: 300, BlindRaiseEvery: time.Minute, WithMuestra: seed%2 == 0, NoFlor: seed%3 == 0})
		folded := NewMatch(nil, 0, 0, 0, false, nil)

		var log []Event
		for range 400 {
			randomStep(live, rng)
			evs := stored(t, live.TakeUnsaved())
			log = append(log, evs...)
			for _, e := range evs {
				seen[e.Kind] = true
				folded.on(e)
			}
			if live.Stage != Settled { // randomStep moved the clock without an event
				assertSame(t, live, folded)
			}
			folded.NextBlindRaise = live.NextBlindRaise
		}

		all, err := FromLog(log)
		if err != nil {
			t.Fatal(err)
		}
		all.NextBlindRaise = live.NextBlindRaise
		assertSame(t, live, all)
	}
	for k := range eventNames {
		if kind := EventKind(k); (Event{Kind: kind}).IsDomain() && !seen[kind] {
			t.Errorf("%v never happened", kind)
		}
	}
}

func TestFromLogRejectsBrokenLog(t *testing.T) {
	if _, err := FromLog([]Event{{Kind: EvFolded, Seat: At(3)}}); err == nil {
		t.Error("no error")
	}
}
