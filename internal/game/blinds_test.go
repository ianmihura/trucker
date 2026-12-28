package game

import (
	"testing"
	"time"
)

func TestRaiseBlinds(t *testing.T) {
	m := newMatch(t, 2, 100, 5, 10)
	m.BlindRaiseEvery = 15 * time.Minute
	// hand starts the next hand, first moving the raise into the past if due.
	hand := func(due bool, wantSB, wantBB int, wantRaised bool) {
		t.Helper()
		if due {
			m.NextBlindRaise = time.Now().Add(-time.Second)
		}
		for _, p := range m.Players {
			p.Chips = 100
		}
		raised := false
		for _, ev := range m.StartHand() {
			raised = raised || ev.Kind == EvBlindsRaised
		}
		if m.SB != wantSB || m.BB != wantBB || raised != wantRaised || m.CurrentBet != wantBB {
			t.Fatalf("got %d/%d raised %v bet %d, want %d/%d raised %v", m.SB, m.BB, raised, m.CurrentBet, wantSB, wantBB, wantRaised)
		}
	}
	hand(false, 5, 10, false) // the clock starts
	if d := time.Until(m.NextBlindRaise); d < 14*time.Minute || d > 15*time.Minute {
		t.Fatalf("next raise in %v", d)
	}
	hand(false, 5, 10, false)
	hand(true, 10, 20, true)
	hand(false, 10, 20, false)
	hand(true, 20, 40, true)
	hand(true, 40, 80, true)
	hand(true, 80, 160, true)
	hand(true, 80, 160, false) // 320 is more than the 200 chips in play

	m.BlindRaiseEvery = 0
	hand(true, 80, 160, false)
}
