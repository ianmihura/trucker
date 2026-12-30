package game

import (
	"math/rand/v2"
	"testing"
	"time"

	"trucker/internal/card"
)

// newMuestraMatch starts a UY hand with blinds 5/10 and a known hidden muestra.
// With 3 players, seat 1 is the dealer and acts first, seat 2 is SB, seat 0 is BB.
func newMuestraMatch(t *testing.T, muestra Card, chips ...int) *Match {
	t.Helper()
	players := make([]*PlayerState, len(chips))
	for i, c := range chips {
		players[i] = &PlayerState{ID: string(rune('a' + i)), Seat: Seat(i), Chips: c}
	}
	m := NewMatch(players, 5, 10, 500, true, rand.New(rand.NewPCG(1, 0)))
	m.StartHand()
	m.hiddenMuestra = &muestra
	return m
}

// act applies an action for the current actor and checks who that is.
func act(t *testing.T, m *Match, seat Seat, kind ActionKind, amount int) []Event {
	t.Helper()
	if !m.ActorSeat.Is(seat) {
		t.Fatalf("actor = %d, want %d (state %v)", m.ActorSeat.Seat, seat, m.StateID)
	}
	if m.Stage == PreFlop && m.Muestra != nil {
		t.Fatal("muestra visible before the reveal")
	}
	return mustApply(t, m, Action{Kind: kind, Seat: seat, Amount: amount})
}

func endReveal(t *testing.T, m *Match) []Event {
	t.Helper()
	if m.StateID != StateEnvidoReveal {
		t.Fatalf("state = %v, want EnvidoReveal", m.StateID)
	}
	m.Deadline = time.Now().Add(-time.Second)
	evs, ok := m.TickEnvidoReveal()
	if !ok {
		t.Fatal("reveal did not end")
	}
	return evs
}

func wantState(t *testing.T, m *Match, state StateID, stage Stage) {
	t.Helper()
	if m.StateID != state || m.Stage != stage {
		t.Fatalf("state = %v/%v, want %v/%v", m.StateID, m.Stage, state, stage)
	}
}

func canDo(m *Match, seat Seat, kind ActionKind) bool {
	for _, k := range m.CState.ValidActions(m, seat) {
		if k == kind {
			return true
		}
	}
	return false
}

var plainMuestra = Card{Rank: 1, Suit: Oro}

// carried opens envido pre-flop with all three players in, then returns to truco.
func carried(t *testing.T, chips ...int) *Match {
	t.Helper()
	m := newMuestraMatch(t, plainMuestra, chips...)
	act(t, m, 1, RaiseEnvido, 20)
	act(t, m, 2, Call, 0)
	evs := act(t, m, 0, Call, 0)
	if hasEvent(evs, EvAnnounced) {
		t.Fatal("points announced before the muestra")
	}
	wantState(t, m, StatePreFlopBlind, PreFlop)
	if m.EnvidoPot != 60 || m.CurrentBet != 10 {
		t.Fatalf("envido pot %d, truco bet %d", m.EnvidoPot, m.CurrentBet)
	}
	return m
}

func TestMuestra_EnvidoCarried_LastRoundThenTricks(t *testing.T) {
	m := carried(t, 500, 500, 500)
	if canDo(m, 1, RaiseEnvido) {
		t.Error("envido can be opened twice before the muestra")
	}
	act(t, m, 1, Call, 0)
	act(t, m, 2, Call, 0)
	evs := act(t, m, 0, Check, 0)
	if ev, ok := findEvent(evs, EvMuestraRevealed); !ok || *ev.Card != plainMuestra {
		t.Fatal("muestra not revealed")
	}

	// All check, SB first.
	wantState(t, m, StateEnvidoBetting, Hand1)
	if canDo(m, 2, Fold) {
		t.Error("fold offered with nothing to call")
	}
	if _, err := m.Apply(Action{Kind: Fold, Seat: 2}); err == nil {
		t.Error("fold accepted with nothing to call")
	}
	act(t, m, 2, Check, 0)
	act(t, m, 0, Check, 0)
	evs = act(t, m, 1, Check, 0)
	if !hasEvent(evs, EvAnnounced) || m.EnvidoPot != 0 {
		t.Error("envido not settled")
	}
	endReveal(t, m)
	wantState(t, m, StatePlaying, Hand1)
	if !m.ActorSeat.Is(2) || canDo(m, 2, RaiseEnvido) {
		t.Errorf("trick 1: actor %d, envido open %v", m.ActorSeat.Seat, canDo(m, 2, RaiseEnvido))
	}
}

func TestMuestra_RaiseInLastRound(t *testing.T) {
	m := carried(t, 500, 500, 500)
	act(t, m, 1, Call, 0)
	act(t, m, 2, Call, 0)
	act(t, m, 0, Check, 0)
	act(t, m, 2, Check, 0)
	act(t, m, 0, Raise, 30)
	act(t, m, 1, Fold, 0)
	act(t, m, 2, Call, 0)
	wantState(t, m, StateEnvidoReveal, Hand1)
	if m.EnvidoScores[1].Kind != EnvidoKindUndeclared {
		t.Error("a folded player announced")
	}
}

func TestMuestra_FoldEnvido_KeepsTruco(t *testing.T) {
	m := newMuestraMatch(t, plainMuestra, 500, 500, 500)
	act(t, m, 1, RaiseEnvido, 20)
	act(t, m, 2, Fold, 0) // SB leaves envido
	act(t, m, 0, Call, 0)
	act(t, m, 1, Call, 0)
	act(t, m, 2, Call, 0)
	act(t, m, 0, Check, 0)
	act(t, m, 0, Check, 0) // last round skips the SB
	act(t, m, 1, Check, 0)
	endReveal(t, m)
	wantState(t, m, StatePlaying, Hand1)
	if !m.ActorSeat.Is(2) {
		t.Errorf("trick 1 actor = %d, want 2", m.ActorSeat.Seat)
	}
}

func TestMuestra_FoldTruco_KeepsEnvido(t *testing.T) {
	m := carried(t, 500, 500, 500)
	setHands(m, [][]Card{
		{{Rank: 4, Suit: Copa}, {Rank: 5, Suit: Basto}, {Rank: 10, Suit: Espada}}, // 5
		{{Rank: 7, Suit: Copa}, {Rank: 6, Suit: Copa}, {Rank: 4, Suit: Basto}},    // 33
		{{Rank: 1, Suit: Espada}, {Rank: 3, Suit: Basto}, {Rank: 12, Suit: Copa}}, // 3
	})
	act(t, m, 1, Fold, 0)
	act(t, m, 2, Call, 0)
	act(t, m, 0, Check, 0)
	act(t, m, 2, Check, 0)
	act(t, m, 0, Check, 0)
	act(t, m, 1, Check, 0) // out of truco, still in envido
	if got := m.Players[1].Chips; got != 540 {
		t.Errorf("envido winner has %d, want 540", got)
	}
	endReveal(t, m)
	for m.Stage != Settled {
		if m.ActorSeat.Is(1) {
			t.Fatal("a player who folded truco got a turn in the tricks")
		}
		playFirst(t, m)
	}
	if totalChips(m) != 1500 {
		t.Errorf("total = %d", totalChips(m))
	}
}

func TestMuestra_FoldBeforeEnvido_FoldsBoth(t *testing.T) {
	m := newMuestraMatch(t, plainMuestra, 500, 500, 500)
	act(t, m, 1, Fold, 0)
	act(t, m, 2, RaiseEnvido, 20)
	act(t, m, 0, Call, 0)
	wantState(t, m, StatePreFlopBlind, PreFlop) // seat 1 was not asked
	act(t, m, 2, Call, 0)
	act(t, m, 0, Check, 0)
	act(t, m, 2, Check, 0)
	act(t, m, 0, Check, 0)
	wantState(t, m, StateEnvidoReveal, Hand1)
}

func TestMuestra_FoldBoth(t *testing.T) {
	m := newMuestraMatch(t, plainMuestra, 500, 500, 500)
	act(t, m, 1, Call, 0)
	act(t, m, 2, RaiseEnvido, 20)
	act(t, m, 0, Call, 0)
	act(t, m, 1, Fold, 0) // envido
	act(t, m, 2, Raise, 40)
	act(t, m, 0, Call, 0)
	act(t, m, 1, Fold, 0) // truco
	act(t, m, 2, Check, 0)
	act(t, m, 0, Check, 0)
	endReveal(t, m)
	wantState(t, m, StatePlaying, Hand1)
	if p := m.Players[1]; !p.Folded || !p.EnvidoFolded || p.Chips != 490 {
		t.Errorf("seat 1 = %+v", p)
	}
}

func TestMuestra_BBOpensForFree(t *testing.T) {
	m := newMuestraMatch(t, plainMuestra, 500, 500, 500)
	act(t, m, 1, Raise, 30)
	act(t, m, 2, Call, 0)
	before := m.Players[0].Chips
	act(t, m, 0, RaiseEnvido, 10)
	if m.Players[0].Chips != before {
		t.Errorf("BB paid %d to open envido", before-m.Players[0].Chips)
	}
	act(t, m, 1, Fold, 0)
	act(t, m, 2, Call, 0)
	act(t, m, 0, Fold, 0) // folds truco, stays in envido
	wantState(t, m, StateEnvidoBetting, Hand1)
	act(t, m, 2, Check, 0)
	act(t, m, 0, Check, 0)
	wantState(t, m, StateEnvidoReveal, Hand1)
}

func TestMuestra_BBFolds_BlindGoesToLaterEnvido(t *testing.T) {
	m := newMuestraMatch(t, plainMuestra, 500, 500, 500)
	act(t, m, 1, Raise, 30)
	act(t, m, 2, Call, 0)
	act(t, m, 0, Fold, 0)
	wantState(t, m, StatePlaying, Hand1)
	act(t, m, 2, RaiseEnvido, 20) // still open in trick 1
	evs := act(t, m, 1, Call, 0)
	paid := 0
	for _, ev := range evs {
		if ev.Kind == EvPotAwarded {
			paid += ev.Amount
			if ev.Seat.Is(0) || ev.Refund {
				t.Errorf("award %+v, want a win for seat 1 or 2", ev)
			}
		}
	}
	if paid != 50 {
		t.Errorf("paid %d, want 50", paid)
	}
}

func TestMuestra_EnvidoNeverOpened_RefundsBB(t *testing.T) {
	m := newMuestraMatch(t, plainMuestra, 500, 500, 500)
	act(t, m, 1, Raise, 30)
	act(t, m, 2, Call, 0)
	act(t, m, 0, Fold, 0)
	var evs []Event
	for m.Stage != Settled {
		if m.Stage > Hand1 && canDo(m, m.ActorSeat.Seat, RaiseEnvido) {
			t.Error("envido open after trick 1")
		}
		evs = append(evs, playFirst(t, m)...)
	}
	ev, _ := findEvent(evs, EvPotAwarded)
	if !ev.Seat.Is(0) || ev.Amount != 10 || !ev.Refund {
		t.Errorf("first award = %+v, want the BB refund", ev)
	}
}

func TestMuestra_EnvidoWalkoverPreFlop(t *testing.T) {
	m := newMuestraMatch(t, plainMuestra, 500, 500, 500)
	act(t, m, 1, RaiseEnvido, 20)
	act(t, m, 2, Fold, 0)
	evs := act(t, m, 0, Fold, 0)
	if ev, ok := findEvent(evs, EvPotAwarded); !ok || !ev.Seat.Is(1) || ev.Amount != 30 {
		t.Errorf("award = %+v", ev)
	}
	act(t, m, 1, Call, 0)
	act(t, m, 2, Call, 0)
	act(t, m, 0, Check, 0)
	wantState(t, m, StatePlaying, Hand1)
	if canDo(m, 2, RaiseEnvido) {
		t.Error("envido can be opened again")
	}
}

func TestMuestra_TrucoWalkover_PlaysEnvidoThenSettlesOnce(t *testing.T) {
	m := carried(t, 500, 500, 500)
	act(t, m, 1, Fold, 0)
	evs := act(t, m, 2, Fold, 0)
	if !hasEvent(evs, EvMuestraRevealed) || hasEvent(evs, EvHandWon) {
		t.Fatal("want the muestra and no settlement yet")
	}
	act(t, m, 2, Check, 0)
	act(t, m, 0, Check, 0)
	act(t, m, 1, Check, 0)
	evs = endReveal(t, m)
	if ev, ok := findEvent(evs, EvHandWon); !ok || len(ev.Winners) != 1 || ev.Winners[0] != 0 {
		t.Errorf("hand won = %+v", ev)
	}
	m.Deadline = time.Now().Add(-time.Second)
	if _, again := m.TickEnvidoReveal(); again {
		t.Error("the hand settled twice")
	}
	if totalChips(m) != 1500 {
		t.Errorf("total = %d", totalChips(m))
	}
}

func TestMuestra_TrucoWalkover_NoEnvido_MuestraStaysHidden(t *testing.T) {
	m := newMuestraMatch(t, plainMuestra, 500, 500, 500)
	act(t, m, 1, Fold, 0)
	evs := act(t, m, 2, Fold, 0)
	if m.Stage != Settled || m.Muestra != nil || hasEvent(evs, EvMuestraRevealed) {
		t.Errorf("stage %v, muestra %v", m.Stage, m.Muestra)
	}
}

// The one player with chips left still gets a turn once the muestra is out.
func TestMuestra_LastRound_OthersAllIn(t *testing.T) {
	m := newMuestraMatch(t, plainMuestra, 50, 500, 50)
	act(t, m, 1, RaiseEnvido, 40)
	act(t, m, 2, Call, 0) // 50-5 blind = 45, 5 left
	act(t, m, 0, Call, 0) // 50-20 blinds = 30, all-in with 40 in envido
	act(t, m, 1, Call, 0)
	act(t, m, 2, Call, 0) // all-in
	wantState(t, m, StateEnvidoBetting, Hand1)
	if m.Muestra == nil {
		t.Fatal("muestra hidden in the last round")
	}
	if canDo(m, 1, Raise) || !canDo(m, 1, Check) {
		t.Errorf("actions = %v, want only check", m.CState.ValidActions(m, 1))
	}
	act(t, m, 1, Check, 0)
	wantState(t, m, StateEnvidoReveal, Hand1)
}

func TestMuestra_AllInOnTrucoBeforeEnvido_IsOutOfEnvido(t *testing.T) {
	m := newMuestraMatch(t, plainMuestra, 500, 30, 500)
	act(t, m, 1, Raise, 30) // all-in
	act(t, m, 2, RaiseEnvido, 20)
	act(t, m, 0, Call, 0)
	if !m.Players[1].EnvidoFolded || m.Players[1].Folded {
		t.Errorf("seat 1 = %+v", m.Players[1])
	}
	act(t, m, 2, Call, 0)
	act(t, m, 0, Call, 0)
	act(t, m, 2, Check, 0)
	act(t, m, 0, Check, 0)
	if m.EnvidoScores[1].Kind != EnvidoKindUndeclared {
		t.Error("a player with no envido chips announced")
	}
}

func TestMuestra_PiezasCountForEnvidoAndTricks(t *testing.T) {
	m := newMuestraMatch(t, Card{Rank: 2, Suit: Oro}, 500, 500)
	drivePreFlop(t, m)
	sb := m.ActorSeat.Seat
	hands := make([][]Card, 2)
	hands[sb] = []Card{{Rank: 1, Suit: Espada}, {Rank: 7, Suit: Oro}, {Rank: 6, Suit: Oro}}     // 33
	hands[1-sb] = []Card{{Rank: 12, Suit: Oro}, {Rank: 7, Suit: Copa}, {Rank: 4, Suit: Espada}} // 12 plays as the 2: 37
	setHands(m, hands)
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: sb, Amount: 10})
	mustApply(t, m, Action{Kind: Check, Seat: 1 - sb})
	if got := m.EnvidoScores[1-sb].Points; got != 37 {
		t.Errorf("envido = %d, want 37", got)
	}
	endReveal(t, m)
	playFirst(t, m)
	playFirst(t, m)
	if got := m.Tricks[0].Outcome; got != (card.TrickOutcome{Kind: card.Won, Winner: 1 - sb}) {
		t.Errorf("trick outcome = %+v, want the 12 as a pieza", got)
	}
}

// Random legal play must never stall, lose chips or settle a hand twice.
func TestRandomMatches(t *testing.T) {
	for _, withMuestra := range []bool{false, true} {
		for seed := range uint64(2000) {
			rng := rand.New(rand.NewPCG(seed, 9))
			players := make([]*PlayerState, 2+rng.IntN(8))
			total := 0
			for i := range players {
				chips := 5 + rng.IntN(300)
				total += chips
				players[i] = &PlayerState{ID: string(rune('a' + i)), Seat: Seat(i), Chips: chips}
			}
			m := NewMatch(players, 5, 10, 500, withMuestra, rng)
			for range 12 {
				if m.StateID == StateEnd {
					break
				}
				playRandomHand(t, m, rng, total)
				if t.Failed() {
					t.Fatalf("muestra=%v seed=%d", withMuestra, seed)
				}
			}
		}
	}
}

func playRandomHand(t *testing.T, m *Match, rng *rand.Rand, total int) {
	evs := m.StartHand()
	won := 0
	for step := 0; m.Stage != Settled; step++ {
		if step > 2000 {
			t.Errorf("hand does not end: %v/%v", m.StateID, m.Stage)
			return
		}
		if m.withMuestra && (m.Muestra == nil) != (m.Stage == PreFlop) {
			t.Errorf("muestra %v at %v", m.Muestra, m.Stage)
		}
		if m.StateID == StateEnvidoReveal {
			m.Deadline = time.Now().Add(-time.Second)
			evs, _ = m.TickEnvidoReveal()
		} else {
			if m.playerAt(m.ActorSeat) == nil {
				t.Errorf("no actor in %v/%v", m.StateID, m.Stage)
				return
			}
			kinds := m.CState.ValidActions(m, m.ActorSeat.Seat)
			if len(kinds) == 0 {
				t.Errorf("seat %d is stuck in %v/%v", m.ActorSeat.Seat, m.StateID, m.Stage)
				return
			}
			p := m.Players[m.ActorSeat.Seat]
			a := Action{Kind: kinds[rng.IntN(len(kinds))], Seat: m.ActorSeat.Seat}
			if a.Kind == Fold && rng.IntN(3) > 0 {
				a.Kind = kinds[rng.IntN(len(kinds))]
			}
			low, high := m.BB, p.Chips
			switch a.Kind {
			case PlayCard:
				a.Card = &p.Hand[rng.IntN(len(p.Hand))]
			case Raise:
				low, high = m.CurrentBet+m.BB, p.Chips+p.BetThisRound
			case RaiseEnvido:
				high = p.Chips + p.EnvidoBlind
			}
			a.Amount = min(low, high)
			if high > low && rng.IntN(2) == 0 {
				a.Amount = low + rng.IntN(high-low+1)
			}
			if rng.IntN(5) == 0 {
				a.Amount = high
			}
			var err error
			if evs, err = m.Apply(a); err != nil {
				t.Errorf("legal action %+v rejected in %v/%v: %v", a, m.StateID, m.Stage, err)
				return
			}
		}
		for _, ev := range evs {
			if ev.Kind == EvHandWon {
				won++
			}
		}
		if got := totalChips(m) + m.MainPot + m.EnvidoPot; got != total {
			t.Errorf("chips = %d, want %d", got, total)
			return
		}
	}
	if won > 1 {
		t.Errorf("hand settled %d times", won)
	}
}
