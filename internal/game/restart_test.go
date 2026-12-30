package game

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// endedMatch is a three-player match that p0 won.
func endedMatch() *Match {
	m := NewMatch([]*PlayerState{
		{ID: "p0", Seat: 0, Chips: 500}, {ID: "p1", Seat: 1}, {ID: "p2", Seat: 2}, nil,
	}, 5, 10, 200, false, rand.New(rand.NewPCG(1, 0)))
	m.SB, m.BB = 40, 80 // the blinds went up
	m.advanceMatch()
	return m
}

func TestRestart(t *testing.T) {
	m := endedMatch()
	if m.StateID != StateEnd || !m.Winner.Is(0) {
		t.Fatalf("state %v, winner %d", m.StateID, m.Winner.Seat)
	}
	if m.Players[1] == nil {
		t.Error("the loser's cards are gone")
	}
	if _, err := m.Apply(Action{Kind: Sit, Seat: 3, PlayerID: "p3"}); err == nil {
		t.Error("sat down in a finished match")
	}
	if !m.Restart() || m.StateID != StateWaiting || m.seatedCount() != 0 || m.SB != 5 || m.BB != 10 {
		t.Fatalf("state %v, %d seated, blinds %d/%d", m.StateID, m.seatedCount(), m.SB, m.BB)
	}
	if m.Restart() {
		t.Error("the second restart did something")
	}
	for i, id := range []string{"p1", "p0"} {
		if _, err := m.Apply(Action{Kind: Sit, Seat: Seat(i), PlayerID: id}); err != nil {
			t.Fatal(err)
		}
	}
	if m.StateID != StatePreFlopBlind || m.Players[0].Chips+m.Players[0].CommittedThisHand+m.Players[0].EnvidoCommitted != 200 {
		t.Errorf("no fresh hand: %v", m.StateID)
	}
}

// threeUp is a running hand of three players.
func threeUp() *Match {
	m := NewMatch([]*PlayerState{
		{ID: "p0", Seat: 0, Chips: 500}, {ID: "p1", Seat: 1, Chips: 500}, {ID: "p2", Seat: 2, Chips: 500},
	}, 5, 10, 500, false, rand.New(rand.NewPCG(1, 0)))
	m.StartHand()
	return m
}

func TestLeave(t *testing.T) {
	m := threeUp()
	seat := m.ActorSeat.Seat
	id := m.Players[seat].ID
	if evs := m.Leave(id); !hasEvent(evs, EvPlayerLeft) || m.SeatOf(id).OK {
		t.Fatal("still seated")
	}
	if evs := m.CheckTimers(); !hasEvent(evs, EvFolded) || hasEvent(evs, EvTurnTimedOut) {
		t.Fatalf("no silent fold on their turn: %v", evs)
	}
	if _, err := m.Apply(Action{Kind: Fold, Seat: m.ActorSeat.Seat}); err != nil {
		t.Fatal(err)
	}
	m.StartHand()
	if m.Players[seat] != nil || m.seatedCount() != 2 {
		t.Error("the seat is not free in the next hand")
	}

	// One more leaves between hands: the last player wins the match.
	m.Apply(Action{Kind: Fold, Seat: m.ActorSeat.Seat})
	stays := (seat + 1) % 3
	m.Leave(m.Players[(seat+2)%3].ID)
	if evs := m.StartHand(); !hasEvent(evs, EvGameOver) || !m.Winner.Is(stays) {
		t.Errorf("winner %d, want %d", m.Winner.Seat, stays)
	}
}

func TestEveryoneLeaves(t *testing.T) {
	m := threeUp()
	for _, id := range []string{"p0", "p1", "p2"} {
		m.Leave(id)
	}
	for range 5 {
		m.CheckTimers()
	}
	if m.StateID != StateWaiting || m.seatedCount() != 0 {
		t.Errorf("state %v with %d seated, want an empty table", m.StateID, m.seatedCount())
	}
}

func TestAwayAfterTwoTimeouts(t *testing.T) {
	m := threeUp()
	p := m.Players[m.ActorSeat.Seat]
	p.Timeouts = 1
	m.Deadline = time.Now().Add(-time.Second)
	if evs := m.CheckTimers(); !hasEvent(evs, EvTurnTimedOut) || !p.Away() {
		t.Fatal("not away after the second timeout")
	}
	m.ActorSeat, p.Folded = At(p.Seat), false
	if evs := m.CheckTimers(); len(evs) == 0 || hasEvent(evs, EvTurnTimedOut) {
		t.Errorf("an away player's turn did not play at once: %v", evs)
	}
	if !m.Back(p.ID) || p.Away() {
		t.Error("still away")
	}
}

func TestTrickBestFollowsFolds(t *testing.T) {
	m := NewMatch([]*PlayerState{
		{ID: "p0", Seat: 0, Chips: 500}, {ID: "p1", Seat: 1, Chips: 500}, {ID: "p2", Seat: 2, Chips: 500},
	}, 5, 10, 500, false, rand.New(rand.NewPCG(1, 0)))
	m.StartHand()
	m.Tricks[0].Cards = []Card{{Rank: 1, Suit: Espada}, {Rank: 3, Suit: Oro}, {Rank: 3, Suit: Copa}}
	m.Stage = Hand2
	m.markTricks()
	if want := []Seat{0}; !slices.Equal(m.TrickBest[0], want) {
		t.Fatalf("trick held by %v, want %v", m.TrickBest[0], want)
	}
	m.foldTruco(m.Players[0])
	if want := []Seat{1, 2}; !slices.Equal(m.TrickBest[0], want) {
		t.Errorf("after the fold: held by %v, want %v", m.TrickBest[0], want)
	}
}

func TestNoFlor(t *testing.T) {
	m := NewMatch([]*PlayerState{{ID: "p0", Hand: []Card{{Rank: 7, Suit: Oro}, {Rank: 6, Suit: Oro}, {Rank: 5, Suit: Oro}}}, nil},
		5, 10, 500, false, nil)
	if got, want := m.HandEnvido(0), (EnvidoScore{Kind: EnvidoKindFlor, Points: 38}); got != want {
		t.Errorf("with flor: %v, want %v", got, want)
	}
	m.NoFlor = true
	if got, want := m.HandEnvido(0), (EnvidoScore{Kind: EnvidoKindPoints, Points: 33}); got != want {
		t.Errorf("without flor: %v, want %v", got, want)
	}
}

// Nobody can act between hands.
func TestNoActorOnceSettled(t *testing.T) {
	m := NewMatch([]*PlayerState{{ID: "p0", Seat: 0, Chips: 500}, {ID: "p1", Seat: 1, Chips: 500}},
		5, 10, 500, false, rand.New(rand.NewPCG(1, 0)))
	m.StartHand()
	if _, err := m.Apply(Action{Kind: Fold, Seat: m.ActorSeat.Seat}); err != nil {
		t.Fatal(err)
	}
	if m.Stage != Settled || m.ActorSeat.OK {
		t.Errorf("stage %v, actor %d", m.Stage, m.ActorSeat.Seat)
	}
	for seat := range Seat(2) {
		if acts := m.CState.ValidActions(m, seat); len(acts) != 0 {
			t.Errorf("seat %d can still do %v", seat, acts)
		}
	}
}
