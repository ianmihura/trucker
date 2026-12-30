package game

import (
	"testing"
	"time"
)

func c(r Rank, s Suit) Card { return Card{Rank: r, Suit: s} }

// An all-in envido winner only wins what each opponent could match. The
// uncalled part of a bigger stack goes back to its owner.
func TestEnvidoSidePots(t *testing.T) {
	m := newMatchStarted(t, 3, 5000)
	drivePreFlop(t, m)
	if m.StateID != StatePlaying {
		t.Fatalf("want Playing, got %v", m.StateID)
	}

	big := m.ActorSeat.Seat
	mid := m.nextActiveSeatAfter(big).Seat
	small := m.nextActiveSeatAfter(mid).Seat
	m.Players[big].Chips = 4000
	m.Players[mid].Chips = 1000
	m.Players[small].Chips = 100

	hands := make([][]Card, 3)
	hands[big] = []Card{c(4, Espada), c(5, Oro), c(6, Basto)}  // 6
	hands[mid] = []Card{c(7, Copa), c(6, Copa), c(4, Basto)}   // 33
	hands[small] = []Card{c(5, Espada), c(4, Oro), c(6, Copa)} // 6
	setHands(m, hands)

	committedBefore := make([]int, 3)
	for i, p := range m.Players {
		committedBefore[i] = p.EnvidoCommitted
	}
	total := m.EnvidoPot

	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: big, Amount: 4000 + m.Players[big].EnvidoBlind})
	for m.StateID == StateEnvidoBetting {
		mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})
	}
	if m.StateID != StateEnvidoReveal {
		t.Fatalf("want EnvidoReveal, got %v", m.StateID)
	}
	if m.EnvidoPot != 0 {
		t.Fatalf("envido pot not paid out: %d", m.EnvidoPot)
	}

	got := 0
	for _, p := range m.Players {
		got += p.Chips
	}
	if got != 5100+total {
		t.Fatalf("chips not conserved: got %d want %d", got, 5100+total)
	}
	// mid can win at most its own stake from each opponent.
	midStake := m.Players[mid].EnvidoCommitted
	smallStake := m.Players[small].EnvidoCommitted
	maxMid := midStake*2 + min(smallStake, midStake)
	if m.Players[mid].Chips > maxMid {
		t.Errorf("mid won %d, more than the %d it could cover", m.Players[mid].Chips, maxMid)
	}
	if m.Players[big].Chips < 4000+committedBefore[big]-midStake {
		t.Errorf("big did not get its uncalled chips back: has %d", m.Players[big].Chips)
	}
}

// Main pot tiers above an all-in winner go to whoever won the tricks among
// the players who reached that tier, not to the lowest seat.
func TestMainPotTierGoesToTrickWinner(t *testing.T) {
	m := newMatch(t, 3, 1000, 5, 10)
	m.StartHand()
	for i, p := range m.Players {
		p.Hand = nil
		p.Played = nil
		p.Folded = false
		p.Chips = 1000
		p.CommittedThisHand = []int{100, 500, 500}[i]
	}
	m.MainPot = 1100
	// Seat 0 wins the hand. Between seats 1 and 2, seat 2 wins both tricks.
	m.Tricks[0] = TrickResult{Cards: []Card{c(1, Espada), c(4, Oro), c(7, Oro)}}
	m.Tricks[1] = TrickResult{Cards: []Card{c(1, Basto), c(5, Oro), c(3, Oro)}}

	m.awardMainPot([]Seat{0})
	if m.Players[0].Chips != 1000+300 {
		t.Errorf("seat 0: got %d want %d", m.Players[0].Chips, 1300)
	}
	if m.Players[1].Chips != 1000 {
		t.Errorf("seat 1 got a tier it lost: %d", m.Players[1].Chips)
	}
	if m.Players[2].Chips != 1000+800 {
		t.Errorf("seat 2: got %d want %d", m.Players[2].Chips, 1800)
	}
}

// When the blinds put both players all-in nobody can bet, so the hand must go
// straight to the cards with a live turn timer.
func TestStartHandAllInBlindsGoesToCards(t *testing.T) {
	m := newMatch(t, 2, 10, 10, 20)
	m.Deadline = time.Time{} // a timer misfire between hands clears it
	m.StartHand()

	if m.StateID != StatePlaying {
		t.Fatalf("want Playing, got %v (actor %d)", m.StateID, m.ActorSeat.Seat)
	}
	if !m.ActorSeat.OK || len(m.CState.ValidActions(m, m.ActorSeat.Seat)) == 0 {
		t.Fatalf("actor %d has no actions", m.ActorSeat.Seat)
	}
	if !m.Deadline.After(time.Now()) {
		t.Fatalf("deadline not set: %v", m.Deadline)
	}
}

// Both players all-in on envido during card play: card play must resume with
// a live actor instead of skipping every broke player.
func TestResumeFromEnvidoAllBrokeKeepsPlaying(t *testing.T) {
	m := newMatchStarted(t, 2, 1000)
	drivePreFlop(t, m)
	a := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: a, Amount: m.Players[a].Chips + m.Players[a].EnvidoBlind})
	for m.StateID == StateEnvidoBetting {
		mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})
	}
	m.ResumeFromEnvido()
	if m.Stage == Settled {
		return
	}
	if m.StateID != StatePlaying || !m.ActorSeat.OK {
		t.Fatalf("stalled: state %v actor %d", m.StateID, m.ActorSeat.Seat)
	}
	acts := m.CState.ValidActions(m, m.ActorSeat.Seat)
	for _, k := range acts {
		if k == RaiseTruco || k == RaiseEnvido {
			t.Errorf("broke actor offered %v", k)
		}
	}
	if len(acts) == 0 {
		t.Fatal("actor has no actions")
	}
}
