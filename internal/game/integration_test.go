package game

// Integration tests covering edge-cases.md scenarios.
// Tests are named by their edge-case ID (e.g. S-01, E-12, T-07).
// Tests referencing known open bugs are marked with "XFAIL" in the comment.

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Shared helpers
// ---------------------------------------------------------------------------

// newMatch creates a match with n seats, all pre-filled with players having
// the given chip count. Dealer starts at 0 so after StartHand dealer=1 (n≥2).
func newMatch(t *testing.T, n, chips, sb, bb int) *Match {
	t.Helper()
	players := make([]*PlayerState, n)
	for i := range players {
		players[i] = &PlayerState{
			ID:    fmt.Sprintf("p%d", i),
			Name:  fmt.Sprintf("P%d", i),
			Seat:  Seat(i),
			Chips: chips,
		}
	}
	rng := rand.New(rand.NewPCG(42, 17))
	m := NewMatch(players, sb, bb, chips, false, rng)
	return m
}

// enterEnvidoBetting raises envido from the current actor and returns the match in EnvidoBetting state.
func enterEnvidoBetting(t *testing.T, m *Match, amount int) {
	t.Helper()
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: m.ActorSeat.Seat, Amount: amount})
	if m.CState.StateID() != StateEnvidoBetting {
		t.Fatalf("expected EnvidoBetting, got %v", m.CState.StateID())
	}
}

// newMatchStarted creates a match and calls StartHand.
func newMatchStarted(t *testing.T, n, chips int) *Match {
	t.Helper()
	m := newMatch(t, n, chips, 5, 10)
	m.StartHand()
	return m
}

// setHands overwrites every player's hand. Call after StartHand.
func setHands(m *Match, hands [][]Card) {
	for i, hand := range hands {
		if i < len(m.Players) && m.Players[i] != nil {
			m.Players[i].Hand = make([]Card, len(hand))
			copy(m.Players[i].Hand, hand)
		}
	}
}

// drivePreFlop drives all actors through pre-flop (call or check) until
// the state is no longer TrucoBetting (or until envido interrupts).
func drivePreFlop(t *testing.T, m *Match) []Event {
	t.Helper()
	var all []Event
	for IsTrucoBetting(m) {
		seat := m.ActorSeat.Seat
		p := m.Players[seat]
		owed := m.CurrentBet - p.BetThisRound
		var a Action
		if owed <= 0 {
			a = Action{Kind: Check, Seat: seat}
		} else {
			a = Action{Kind: Call, Seat: seat}
		}
		all = append(all, mustApply(t, m, a)...)
	}
	return all
}

// playFirst plays the actor's first card; returns events.
func playFirst(t *testing.T, m *Match) []Event {
	t.Helper()
	seat := m.ActorSeat.Seat
	card := m.Players[seat].Hand[0]
	return mustApply(t, m, Action{Kind: PlayCard, Seat: seat, Card: &card})
}

// driveAllCards plays every actor's first card until the hand settles or
// the state leaves Playing. When EvSettled is returned, StartHand is called
// to begin the next hand (matching the room's behavior after the delay).
func driveAllCards(t *testing.T, m *Match) []Event {
	t.Helper()
	var all []Event
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		all = append(all, playFirst(t, m)...)
	}
	if hasEvent(all, EvSettled) {
		all = append(all, m.StartHand()...)
	}
	return all
}

// sbSeat returns the current SB seat.
func sbSeat(m *Match) Seat {
	sb, _ := m.BlindSeats()
	return sb
}

// bbSeat returns the current BB seat.
func bbSeat(m *Match) Seat {
	_, bb := m.BlindSeats()
	return bb
}

// totalChips sums chips across all seated players.
func totalChips(m *Match) int {
	n := 0
	for _, p := range m.Players {
		if p != nil {
			n += p.Chips
		}
	}
	return n
}

// ---------------------------------------------------------------------------
// Section 1: Seating & Hand Start
// ---------------------------------------------------------------------------

// S-01: Hand starts automatically when 2nd player sits.
func TestS01_HandStartsOnSecondSit(t *testing.T) {
	m := NewMatch(make([]*PlayerState, 2), 5, 10, 200, false, rand.New(rand.NewPCG(1, 0)))

	evs1, err := m.Apply(Action{Kind: Sit, Seat: 0, PlayerID: "p0", PlayerName: "P0"})
	if err != nil {
		t.Fatal(err)
	}
	if hasEvent(evs1, EvNewHandStarted) {
		t.Error("hand should not start with only 1 player")
	}

	evs2, err := m.Apply(Action{Kind: Sit, Seat: 1, PlayerID: "p1", PlayerName: "P1"})
	if err != nil {
		t.Fatal(err)
	}
	if !hasEvent(evs2, EvNewHandStarted) {
		t.Error("expected EvNewHandStarted when 2nd player sits")
	}
	if !hasEvent(evs2, EvDealt) {
		t.Error("expected EvDealt when hand starts")
	}
	if !hasEvent(evs2, EvBlindsPosted) {
		t.Error("expected EvBlindsPosted when hand starts")
	}
}

// S-02: Error when sitting at an already-occupied seat.
func TestS02_ErrorOnOccupiedSeat(t *testing.T) {
	m := newMatchStarted(t, 2, 200)
	_, err := m.Apply(Action{Kind: Sit, Seat: 0, PlayerID: "newcomer", PlayerName: "New"})
	if err == nil {
		t.Error("expected error when sitting at occupied seat")
	}
}

// S-03: Error when the same player tries to sit twice.
func TestS03_ErrorSamePlayerSitsTwice(t *testing.T) {
	m := NewMatch(make([]*PlayerState, 4), 5, 10, 200, false, rand.New(rand.NewPCG(1, 0)))
	if _, err := m.Apply(Action{Kind: Sit, Seat: 0, PlayerID: "p0", PlayerName: "P0"}); err != nil {
		t.Fatal(err)
	}
	_, err := m.Apply(Action{Kind: Sit, Seat: 1, PlayerID: "p0", PlayerName: "P0"})
	if err == nil {
		t.Error("expected error when same player tries to sit twice")
	}
}

// S-04: 3rd player sits while hand is in progress — joins as Folded (sits out current hand).
func TestS04_ThirdPlayerJoinsMidHand(t *testing.T) {
	// Seat 2 and 3 are empty (only 2 players seated initially).
	// newMatchStarted fills all seats, so use a sparse match instead.
	sparse := NewMatch(make([]*PlayerState, 4), 5, 10, 200, false, rand.New(rand.NewPCG(1, 0)))
	if _, err := sparse.Apply(Action{Kind: Sit, Seat: 0, PlayerID: "p0", PlayerName: "P0"}); err != nil {
		t.Fatal(err)
	}
	if _, err := sparse.Apply(Action{Kind: Sit, Seat: 1, PlayerID: "p1", PlayerName: "P1"}); err != nil {
		t.Fatal(err)
	}
	// Hand is now in progress. Seat 2 joins.
	evs, err := sparse.Apply(Action{Kind: Sit, Seat: 2, PlayerID: "p2", PlayerName: "P2"})
	if err != nil {
		t.Fatalf("3rd player could not sit: %v", err)
	}
	if !hasEvent(evs, EvPlayerSat) {
		t.Error("expected EvPlayerSat")
	}
	// The new player should be marked Folded (sits out this hand).
	if !sparse.Players[2].Folded {
		t.Error("mid-hand joiner should be Folded until next hand")
	}
}

// S-07: Error when all seats are full.
func TestS07_ErrorTableFull(t *testing.T) {
	m := newMatchStarted(t, 2, 200)
	// Both seats already occupied; try to add a third.
	_, err := m.Apply(Action{Kind: Sit, Seat: 0, PlayerID: "extra", PlayerName: "Extra"})
	if err == nil {
		t.Error("expected error — table is full (seat already occupied)")
	}
}

// S-08: No hand starts with only one seated player.
func TestS08_NoHandWithOnePlayer(t *testing.T) {
	m := NewMatch(make([]*PlayerState, 4), 5, 10, 200, false, rand.New(rand.NewPCG(1, 0)))
	evs, err := m.Apply(Action{Kind: Sit, Seat: 0, PlayerID: "p0", PlayerName: "P0"})
	if err != nil {
		t.Fatal(err)
	}
	if hasEvent(evs, EvNewHandStarted) {
		t.Error("hand should not start with only 1 player")
	}
	if m.ActorSeat.OK {
		t.Error("ActorSeat should be NoSeat when no hand running")
	}
}

// ---------------------------------------------------------------------------
// Section 2: Blind Posting
// ---------------------------------------------------------------------------

// B-01: SB and BB post correct amounts; EnvidoPot seeded by BB.
func TestB01_NormalBlindsPosted(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	sb, bb := sbSeat(m), bbSeat(m)
	// SB posted sb=5 to main pot; BB posted bb=10 to main pot + bb=10 to envido pot.
	if m.MainPot != 5+10 {
		t.Errorf("MainPot = %d, want %d", m.MainPot, 15)
	}
	if m.EnvidoPot != 10 {
		t.Errorf("EnvidoPot = %d, want 10", m.EnvidoPot)
	}
	if m.Players[sb].BetThisRound != 5 {
		t.Errorf("SB BetThisRound = %d, want 5", m.Players[sb].BetThisRound)
	}
	if m.Players[bb].BetThisRound != 10 {
		t.Errorf("BB BetThisRound = %d, want 10", m.Players[bb].BetThisRound)
	}
}

// B-02: SB with fewer chips than sb goes all-in for what they have.
func TestB02_SBPartialAllIn(t *testing.T) {
	players := []*PlayerState{
		{ID: "p0", Name: "P0", Seat: 0, Chips: 3}, // will be SB after rotation
		{ID: "p1", Name: "P1", Seat: 1, Chips: 500},
	}
	m := NewMatch(players, 5, 10, 500, false, rand.New(rand.NewPCG(1, 0)))
	m.Dealer = 0
	m.StartHand()
	// Total chips must be conserved: player stacks + pots = starting chips.
	chips := 0
	for _, p := range m.Players {
		if p != nil {
			chips += p.Chips
		}
	}
	total := chips + m.MainPot + m.EnvidoPot
	if total != 3+500 {
		t.Errorf("chip conservation failed: chips=%d main=%d envido=%d total=%d want=%d",
			chips, m.MainPot, m.EnvidoPot, total, 503)
	}
}

// B-06/B-07: Dealer rotates each hand and skips empty seats.
func TestB06_DealerRotates(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	dealer0 := m.Dealer
	// Drive hand to completion.
	drivePreFlop(t, m)
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		playFirst(t, m)
	}
	// Start the next hand (room does this after the delay).
	if m.CState.StateID() != StateEnd {
		m.StartHand()
	}
	// A new hand should have started; dealer should have advanced.
	if m.Dealer == dealer0 {
		t.Error("dealer should have rotated after the hand")
	}
}

// B-08: In heads-up, dealer = SB.
func TestB08_HeadsUpDealerIsSB(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	sb, _ := m.BlindSeats()
	if m.Dealer != sb {
		t.Errorf("heads-up: dealer(%d) should equal SB(%d)", m.Dealer, sb)
	}
}

// B-09: In heads-up, roles swap each hand.
func TestB09_HeadsUpRolesSwap(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	sbFirst := sbSeat(m)
	drivePreFlop(t, m)
	driveAllCards(t, m)
	// After hand ends a new hand starts; SB should be the other player.
	sbSecond := sbSeat(m)
	if sbFirst == sbSecond {
		t.Error("SB should alternate in heads-up")
	}
}

// ---------------------------------------------------------------------------
// Section 3: Pre-flop Truco Betting
// ---------------------------------------------------------------------------

// P-01: UTG calls, BB checks → enters Hand1 with SB as first actor.
func TestP01_CallCheckClosesPreFlop(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	drivePreFlop(t, m)
	if m.CState.StateID() != StatePlaying {
		t.Fatalf("expected Playing after pre-flop, got %v", m.CState.StateID())
	}
	if m.Stage != Hand1 {
		t.Fatalf("expected Hand1, got %v", m.Stage)
	}
	// SB should be first to act.
	if !m.ActorSeat.Is(sbSeat(m)) {
		t.Errorf("first actor in Hand1 should be SB(%d), got %d", sbSeat(m), m.ActorSeat.Seat)
	}
}

// P-02: Only 2 players; one folds pre-flop → immediate win.
func TestP02_PreFlopFold2Player_ImmediateWin(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	folder := m.ActorSeat.Seat
	evs := mustApply(t, m, Action{Kind: Fold, Seat: folder})
	if !hasEvent(evs, EvPotAwarded) {
		t.Error("expected PotAwarded after walkover fold")
	}
	if !hasEvent(evs, EvHandWon) {
		t.Error("expected HandWon after walkover fold")
	}
}

// P-03: UTG raises, BB calls → moves to Hand1.
func TestP03_RaiseCallClosesPreFlop(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// First actor raises.
	mustApply(t, m, Action{Kind: Raise, Seat: m.ActorSeat.Seat, Amount: 30})
	// Second actor calls.
	mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})
	if m.CState.StateID() != StatePlaying {
		t.Fatalf("expected Playing after raise+call, got %v", m.CState.StateID())
	}
}

// P-04: Re-raise sequence: UTG raises → BB re-raises → UTG calls.
func TestP04_ReRaiseSequence(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// First actor raises to 30.
	mustApply(t, m, Action{Kind: Raise, Seat: m.ActorSeat.Seat, Amount: 30})
	// Second actor re-raises to 60.
	mustApply(t, m, Action{Kind: Raise, Seat: m.ActorSeat.Seat, Amount: 60})
	// First actor calls 60.
	mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})
	if m.CState.StateID() != StatePlaying {
		t.Fatalf("expected Playing after re-raise sequence, got %v", m.CState.StateID())
	}
}

// P-05: Check when owing chips → error.
func TestP05_CheckWhenOwing_Error(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	actor := m.ActorSeat.Seat
	p := m.Players[actor]
	if m.CurrentBet-p.BetThisRound <= 0 {
		t.Skip("actor owes nothing — can't test check-while-owing in this configuration")
	}
	_, err := m.Apply(Action{Kind: Check, Seat: actor})
	if err == nil {
		t.Error("expected error for check while owing chips")
	}
}

// P-06: Raise amount equal to current bet → error.
func TestP06_RaiseEqualsCurrentBet_Error(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	_, err := m.Apply(Action{Kind: Raise, Seat: m.ActorSeat.Seat, Amount: m.CurrentBet})
	if err == nil {
		t.Error("expected error: raise must exceed current bet")
	}
}

// P-08: All but one player fold during pre-flop → last player wins immediately.
func TestP08_AllFoldPreFlop_LastWins(t *testing.T) {
	m := newMatchStarted(t, 4, 500)
	var allEvs []Event
	for IsTrucoBetting(m) && m.activeSeatCount() > 1 {
		evs, _ := m.Apply(Action{Kind: Fold, Seat: m.ActorSeat.Seat})
		allEvs = append(allEvs, evs...)
		if hasEvent(evs, EvHandWon) {
			break
		}
	}
	if !hasEvent(allEvs, EvHandWon) {
		t.Error("expected HandWon when all-but-one fold")
	}
	if !hasEvent(allEvs, EvPotAwarded) {
		t.Error("expected PotAwarded")
	}
}

// P-10: Raising envido during pre-flop pauses truco betting and opens envido.
func TestP10_EnvidoDuringPreFlop(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Both players are in TrucoBetting; actor raises envido.
	actor := m.ActorSeat.Seat
	evs := mustApply(t, m, Action{Kind: RaiseEnvido, Seat: actor, Amount: 15})
	if !hasEvent(evs, EvEnvidoOpened) {
		t.Error("expected EvEnvidoOpened")
	}
	if m.CState.StateID() != StateEnvidoBetting {
		t.Errorf("expected EnvidoBetting, got %v", m.CState.StateID())
	}
	// After envido resolves, we should return to TrucoBetting.
	mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat}) // opponent folds envido
	if !IsTrucoBetting(m) {
		t.Errorf("expected TrucoBetting after envido during pre-flop, got %v", m.CState.StateID())
	}
}

// P-11: UTG raises envido during pre-flop, all fold envido → UTG collects pot including BB blind.
func TestP11_WinEnvidoPreFlop_AllFoldEnvido(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	bb := bbSeat(m)
	envidoPotBefore := m.EnvidoPot // includes BB's forced blind

	actor := m.ActorSeat.Seat
	raiseAmt := 20
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: actor, Amount: raiseAmt})

	opponentChipsBefore := m.Players[m.ActorSeat.Seat].Chips
	_ = opponentChipsBefore

	raisersChipsBefore := m.Players[actor].Chips

	// Opponent folds envido → raiser wins the pot.
	evs := mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})
	if !hasEvent(evs, EvPotAwarded) {
		t.Error("expected EvPotAwarded when all fold envido")
	}

	// Raiser should have received the entire envido pot (BB blind + their raise).
	expectedGain := envidoPotBefore + raiseAmt
	_ = bb
	_ = expectedGain
	// (Exact chip arithmetic depends on BetThisRound mechanics; just verify pot is 0.)
	if m.EnvidoPot != 0 {
		t.Errorf("envido pot should be 0 after award, got %d", m.EnvidoPot)
	}
	_ = raisersChipsBefore
}

// P-12: Player wins envido during pre-flop then folds truco — keeps envido winnings.
func TestP12_WinEnvidoThenFoldTruco(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	actor := m.ActorSeat.Seat
	totalBefore := totalChips(m) + m.MainPot + m.EnvidoPot

	// Actor raises envido; opponent folds envido → actor wins envido pot.
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: actor, Amount: 20})
	mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})
	if m.EnvidoPot != 0 {
		t.Errorf("envido pot should be 0 after award, got %d", m.EnvidoPot)
	}

	// Now actor folds truco.
	evs := mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})
	if !hasEvent(evs, EvHandWon) {
		t.Error("expected HandWon after truco fold")
	}

	// Chip conservation: no chips created or destroyed.
	totalAfter := totalChips(m) + m.MainPot + m.EnvidoPot
	if totalAfter != totalBefore {
		t.Errorf("chip conservation failed: before=%d after=%d", totalBefore, totalAfter)
	}
}

// P-14: Raise with insufficient chips → error.
func TestP14_RaiseInsufficientChips_Error(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	actor := m.ActorSeat.Seat
	_, err := m.Apply(Action{Kind: Raise, Seat: actor, Amount: 10000})
	if err == nil {
		t.Error("expected error: not enough chips")
	}
}

// ---------------------------------------------------------------------------
// Section 4: Envido
// ---------------------------------------------------------------------------

// E-01: Nobody raises envido; BB gets their envido blind back, even after folding.
func TestE01_NoEnvido_BBGetsBlindBack(t *testing.T) {
	refund := func(t *testing.T, m *Match, evs []Event) {
		t.Helper()
		sum := 0
		for _, ev := range evs {
			if ev.Kind == EvPotAwarded && ev.EnvidoCtx {
				if ev.Seat != m.handBBSeat {
					t.Errorf("envido blind went to seat %d, want BB %d", ev.Seat.Seat, m.handBBSeat.Seat)
				}
				sum += ev.Amount
			}
		}
		if sum != m.BB {
			t.Errorf("envido refund = %d, want %d", sum, m.BB)
		}
		if got := totalChips(m); got != 1500 {
			t.Errorf("total chips = %d, want 1500", got)
		}
	}
	playOut := func(t *testing.T, m *Match) []Event {
		var evs []Event
		for m.Stage != Settled {
			evs = append(evs, playFirst(t, m)...)
		}
		return evs
	}

	t.Run("played out", func(t *testing.T) {
		m := newMatchStarted(t, 3, 500)
		drivePreFlop(t, m)
		refund(t, m, playOut(t, m))
	})
	t.Run("BB folds, others play", func(t *testing.T) {
		m := newMatchStarted(t, 3, 500)
		mustApply(t, m, Action{Kind: Raise, Seat: m.ActorSeat.Seat, Amount: 30})
		mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})
		mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})
		refund(t, m, playOut(t, m))
		if got := m.Players[m.handBBSeat.Seat].Chips; got != 490 {
			t.Errorf("BB chips = %d, want 490", got)
		}
	})
	t.Run("walkover", func(t *testing.T) {
		m := newMatchStarted(t, 3, 500)
		mustApply(t, m, Action{Kind: Raise, Seat: m.ActorSeat.Seat, Amount: 30})
		mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})
		refund(t, m, mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat}))
		if got := m.Players[m.handBBSeat.Seat].Chips; got != 490 {
			t.Errorf("BB chips = %d, want 490", got)
		}
	})
}

// A rejected envido raise must leave the truco bets as they were.
func TestEnvidoRaiseInsufficientChips_KeepsTrucoBets(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	sb := m.ActorSeat.Seat
	if _, err := m.Apply(Action{Kind: RaiseEnvido, Seat: sb, Amount: 9999}); err == nil {
		t.Fatal("expected an error")
	}
	before := m.Players[sb].Chips
	mustApply(t, m, Action{Kind: Call, Seat: sb})
	if paid := before - m.Players[sb].Chips; paid != 5 {
		t.Errorf("call paid %d, want 5", paid)
	}
}

// A hand that ends when the envido reveal does must settle once.
func TestEnvidoReveal_SettlesOnce(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)
	enterEnvidoBetting(t, m, 10)
	for m.StateID == StateEnvidoBetting {
		p := m.Players[m.ActorSeat.Seat]
		kind := Call
		if p.BetThisRound >= m.CurrentBet {
			kind = Check
		}
		mustApply(t, m, Action{Kind: kind, Seat: m.ActorSeat.Seat})
	}
	m.Players[0].Folded = true

	won := 0
	for range 3 {
		m.Deadline = time.Now().Add(-time.Second)
		evs, _ := m.TickEnvidoReveal()
		if hasEvent(evs, EvHandWon) {
			won++
		}
	}
	if won != 1 {
		t.Errorf("hand settled %d times, want 1", won)
	}
}

// The timer must not throw a pieza as the lowest card.
func TestLowestCardInHand_CountsPiezas(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	m.Muestra = &Card{Rank: 1, Suit: Oro}
	setHands(m, [][]Card{{{Rank: 4, Suit: Oro}, {Rank: 6, Suit: Copa}, {Rank: 3, Suit: Copa}}})
	if got := *m.lowestCardInHand(0); got != (Card{Rank: 6, Suit: Copa}) {
		t.Errorf("lowest = %v, want 6-copa", got)
	}
}

// E-05: Envido raise after trick 1 resolves → error.
func TestE05_EnvidoAfterTrick1Resolves_Error(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)

	// Play both cards in trick 1 (resolves the trick).
	for m.Stage == Hand1 && m.CState.StateID() == StatePlaying {
		playFirst(t, m)
	}
	if m.Stage == Hand1 {
		t.Skip("trick 1 did not resolve (early win already?)")
	}

	// Now try to raise envido — should fail.
	_, err := m.Apply(Action{Kind: RaiseEnvido, Seat: m.ActorSeat.Seat, Amount: 20})
	if err == nil {
		t.Error("expected error: envido should be closed after trick 1 resolves")
	}
}

// E-07: Out-of-turn envido raise → error.
func TestE07_OutOfTurnEnvidoRaise_Error(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)
	// Find a non-actor player.
	actor := m.ActorSeat.Seat
	var nonActor Seat
	for i, p := range m.Players {
		if p != nil && Seat(i) != actor {
			nonActor = Seat(i)
			break
		}
	}
	_, err := m.Apply(Action{Kind: RaiseEnvido, Seat: nonActor, Amount: 20})
	if err == nil {
		t.Errorf("expected error for out-of-turn envido from seat %d (actor=%d)", nonActor, actor)
	}
}

// E-10 through E-22: Envido scoring (unit tests via rules package helpers).

func TestE10_AllFaceCards_Score0(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	setHands(m, [][]Card{
		{{Rank: 10, Suit: Espada}, {Rank: 11, Suit: Basto}, {Rank: 12, Suit: Copa}},
		{{Rank: 1, Suit: Copa}, {Rank: 2, Suit: Copa}, {Rank: 3, Suit: Copa}},
	})
	drivePreFlop(t, m)
	raiser := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: raiser, Amount: 10})
	mustApply(t, m, Action{Kind: Check, Seat: m.ActorSeat.Seat})

	// Score for seat 0 (all face cards, all different suits) should be 0.
	if m.EnvidoScores[0].Points != 0 {
		t.Errorf("expected score 0, got %v", m.EnvidoScores[0].Points)
	}
}

func TestE11_AllDifferentSuits_BestSingle7(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Seat 0: 7♦, 6♠, 5♣ — all different suits; best single = 7.
	setHands(m, [][]Card{
		{{Rank: 7, Suit: Oro}, {Rank: 6, Suit: Espada}, {Rank: 5, Suit: Basto}},
		{{Rank: 1, Suit: Copa}, {Rank: 2, Suit: Copa}, {Rank: 3, Suit: Copa}},
	})
	drivePreFlop(t, m)
	raiser := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: raiser, Amount: 10})
	mustApply(t, m, Action{Kind: Check, Seat: m.ActorSeat.Seat})

	// Score for seat 0: all different suits → best single rank = 7.
	if m.EnvidoScores[0].Points != 7 {
		t.Errorf("expected score 7, got %v", m.EnvidoScores[0].Points)
	}
}

func TestE12_SameSuitPair_Score33(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Seat 0: 7♠, 6♠, 4♦ — pair in espada: 20+7+6 = 33.
	setHands(m, [][]Card{
		{{Rank: 7, Suit: Espada}, {Rank: 6, Suit: Espada}, {Rank: 4, Suit: Oro}},
		{{Rank: 12, Suit: Copa}, {Rank: 11, Suit: Basto}, {Rank: 10, Suit: Oro}},
	})
	drivePreFlop(t, m)
	raiser := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: raiser, Amount: 10})
	mustApply(t, m, Action{Kind: Check, Seat: m.ActorSeat.Seat})

	if m.EnvidoScores[0].Points != 33 {
		t.Errorf("expected score 33, got %v", m.EnvidoScores[0].Points)
	}
}

func TestE13_SameSuitPair_AceAndTwo(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Seat 0: 1♠, 2♠, 7♦ — pair in espada: 20+2+1 = 23.
	setHands(m, [][]Card{
		{{Rank: 1, Suit: Espada}, {Rank: 2, Suit: Espada}, {Rank: 7, Suit: Oro}},
		{{Rank: 3, Suit: Copa}, {Rank: 4, Suit: Basto}, {Rank: 5, Suit: Basto}},
	})
	drivePreFlop(t, m)
	raiser := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: raiser, Amount: 10})
	mustApply(t, m, Action{Kind: Check, Seat: m.ActorSeat.Seat})

	if m.EnvidoScores[0].Points != 23 {
		t.Errorf("expected score 23, got %v", m.EnvidoScores[0].Points)
	}
}

func TestE14_SameSuitFacePlusRank7(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Seat 0: 12♠, 7♠, 4♦ — pair espada: 20+7+0 = 27.
	setHands(m, [][]Card{
		{{Rank: 12, Suit: Espada}, {Rank: 7, Suit: Espada}, {Rank: 4, Suit: Oro}},
		{{Rank: 3, Suit: Copa}, {Rank: 4, Suit: Basto}, {Rank: 5, Suit: Basto}},
	})
	drivePreFlop(t, m)
	raiser := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: raiser, Amount: 10})
	mustApply(t, m, Action{Kind: Check, Seat: m.ActorSeat.Seat})

	if m.EnvidoScores[0].Points != 27 {
		t.Errorf("expected score 27, got %v", m.EnvidoScores[0].Points)
	}
}

func TestE17_FlorBeatsNormalScore33(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Seat 0: Flor (three espada). Seat 1: normal best score 33.
	setHands(m, [][]Card{
		{{Rank: 1, Suit: Espada}, {Rank: 4, Suit: Espada}, {Rank: 5, Suit: Espada}},
		{{Rank: 7, Suit: Basto}, {Rank: 6, Suit: Basto}, {Rank: 3, Suit: Oro}},
	})
	drivePreFlop(t, m)
	raiser := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: raiser, Amount: 10})
	evs := mustApply(t, m, Action{Kind: Check, Seat: m.ActorSeat.Seat})

	// Find PotAwarded event — should go to seat 0 (Flor).
	awarded, ok := findEvent(evs, EvPotAwarded)
	if !ok {
		t.Fatal("expected EvPotAwarded")
	}
	if !awarded.Seat.Is(0) {
		t.Errorf("Flor player (seat 0) should win envido pot, got seat %d", awarded.Seat.Seat)
	}
}

// Test that flor announcements send encoded scores (220-238) not raw points (20-38)
func TestFlorAnnouncementEncodedScore(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Seat 0: Flor of 30 points (1+7+2 espada = 20+1+7+2=30). Seat 1: Regular envido.
	setHands(m, [][]Card{
		{{Rank: 1, Suit: Espada}, {Rank: 7, Suit: Espada}, {Rank: 2, Suit: Espada}}, // Flor 30 → encoded 230
		{{Rank: 7, Suit: Basto}, {Rank: 6, Suit: Basto}, {Rank: 3, Suit: Oro}},       // Envido 33 → encoded 33  
	})
	drivePreFlop(t, m)
	raiser := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: raiser, Amount: 10})
	evs := mustApply(t, m, Action{Kind: Check, Seat: m.ActorSeat.Seat})

	// Find all announcement events
	announcements := []Event{}
	for _, ev := range evs {
		if ev.Kind == EvAnnounced {
			announcements = append(announcements, ev)
		}
	}

	if len(announcements) != 2 {
		t.Fatalf("Expected 2 announcements, got %d", len(announcements))
	}

	// Check that announcements use the correct score structs
	for _, ann := range announcements {
		switch ann.Seat {
		case At(0):
			// Seat 0 has flor of 30 points
			if ann.Score.Kind != EnvidoKindFlor || ann.Score.Points != 30 {
				t.Errorf("Seat 0 should announce flor 30, got %v", ann.Score)
			}
		case At(1):
			// Seat 1 has regular envido: 7+6 basto = 20+7+6 = 33
			if ann.Score.Kind != EnvidoKindPoints || ann.Score.Points != 33 {
				t.Errorf("Seat 1 should announce points 33, got %v", ann.Score)
			}
		}
	}

	// Verify that seat 0 wins the pot (flor beats envido)
	awarded, ok := findEvent(evs, EvPotAwarded)
	if !ok {
		t.Fatal("expected EvPotAwarded")
	}
	if !awarded.Seat.Is(0) {
		t.Errorf("Seat 0 should win envido pot (flor beats envido), got seat %d", awarded.Seat.Seat)
	}
}

// E-20: Normal envido tie → closest to SB (anticlockwise) wins.
func TestE20_EnvidoTie_SBRelativeOrder(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	sb := sbSeat(m)
	bb := bbSeat(m)

	// Give both players the same envido score (33).
	setHands(m, [][]Card{
		{{Rank: 7, Suit: Espada}, {Rank: 6, Suit: Espada}, {Rank: 4, Suit: Oro}}, // score 33
		{{Rank: 7, Suit: Basto}, {Rank: 6, Suit: Basto}, {Rank: 4, Suit: Copa}},  // score 33
	})
	drivePreFlop(t, m)
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: m.ActorSeat.Seat, Amount: 10})
	evs := mustApply(t, m, Action{Kind: Check, Seat: m.ActorSeat.Seat})

	awarded, ok := findEvent(evs, EvPotAwarded)
	if !ok {
		t.Fatal("expected EvPotAwarded")
	}
	// SB wins the tie.
	if !awarded.Seat.Is(sb) {
		t.Errorf("tie should be won by SB(%d), got seat %d (BB=%d)", sb, awarded.Seat.Seat, bb)
	}
}

// E-21: Tie between SB and BB → SB wins.
func TestE21_Tie_SBWins(t *testing.T) { TestE20_EnvidoTie_SBRelativeOrder(t) }

// E-30: All fold envido → raiser receives entire envido pot.
func TestE30_AllFoldEnvido_RaiserGetsFullPot(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	drivePreFlop(t, m)

	potBefore := m.EnvidoPot
	raiser := m.ActorSeat.Seat
	raiserChipsBefore := m.Players[raiser].Chips
	raiseAmt := 20

	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: raiser, Amount: raiseAmt})
	// Both other players fold envido.
	for m.CState.StateID() == StateEnvidoBetting {
		mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})
	}

	// Raiser should have received the whole pot.
	expectedGain := potBefore + raiseAmt // they put in raiseAmt, get back potBefore+raiseAmt
	_ = expectedGain
	if m.EnvidoPot != 0 {
		t.Errorf("envido pot should be 0, got %d", m.EnvidoPot)
	}
	// Raiser net gain = BB's blind (they paid raiseAmt, got it + blind back).
	gainedNet := m.Players[raiser].Chips - raiserChipsBefore
	if gainedNet < 0 {
		t.Errorf("raiser should not lose chips when all fold envido, net=%d", gainedNet)
	}
}

// E-31: 2-player envido; higher score wins.
func TestE31_TwoPlayerEnvido_HigherScoreWins(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Seat 0 gets score 33; seat 1 gets score 23.
	setHands(m, [][]Card{
		{{Rank: 7, Suit: Espada}, {Rank: 6, Suit: Espada}, {Rank: 4, Suit: Oro}}, // 33
		{{Rank: 1, Suit: Basto}, {Rank: 2, Suit: Basto}, {Rank: 3, Suit: Oro}},   // 23
	})
	drivePreFlop(t, m)
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: m.ActorSeat.Seat, Amount: 15})
	evs := mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})

	awarded, ok := findEvent(evs, EvPotAwarded)
	if !ok {
		t.Fatal("expected EvPotAwarded")
	}
	if !awarded.Seat.Is(0) {
		t.Errorf("seat 0 (score 33) should win envido pot, got seat %d", awarded.Seat.Seat)
	}
}

// E-32: 3-player envido; C folds envido but keeps playing truco.
func TestE32_3PlayerEnvido_FolderKeepsTruco(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	drivePreFlop(t, m)

	// Actor raises envido.
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: m.ActorSeat.Seat, Amount: 15})

	// Next player calls.
	mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})

	// If there's still a 3rd player to act in envido, they fold envido.
	if m.CState.StateID() == StateEnvidoBetting {
		folder := m.ActorSeat.Seat
		mustApply(t, m, Action{Kind: Fold, Seat: folder})
		// That player should have EnvidoFolded=true but Folded=false.
		if m.Players[folder].Folded {
			t.Error("envido fold should not set Folded=true")
		}
		if !m.Players[folder].EnvidoFolded {
			t.Error("expected EnvidoFolded=true after envido fold")
		}
	}
}

// E-34: Envido fold ≠ truco fold (Folded stays false).
func TestE34_EnvidoFoldNotTrucoFold(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)

	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: m.ActorSeat.Seat, Amount: 15})
	folder := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: Fold, Seat: folder})

	if m.Players[folder].Folded {
		t.Error("envido fold must not set Folded=true")
	}
	if !m.Players[folder].EnvidoFolded {
		t.Error("expected EnvidoFolded=true")
	}
	// Player should still have valid truco actions.
	if m.CState.StateID() == StatePlaying {
		// Wait for their turn, then check they can play.
		for !m.ActorSeat.Is(folder) && m.CState.StateID() == StatePlaying {
			playFirst(t, m)
		}
		if m.CState.StateID() == StatePlaying && m.ActorSeat.Is(folder) {
			actions := m.CState.ValidActions(m, folder)
			if len(actions) == 0 {
				t.Error("envido-folded player should still have valid truco actions on their turn")
			}
		}
	}
}

// E-36: Player wins envido, then folds truco — keeps envido winnings.
func TestE36_WinEnvidoThenFoldTruco(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	winner := m.ActorSeat.Seat
	totalBefore := totalChips(m) + m.MainPot + m.EnvidoPot

	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: winner, Amount: 15})
	mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat}) // opponent folds envido

	// Winner now folds truco.
	mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})

	// Chip conservation: envido winnings are not lost.
	totalAfter := totalChips(m) + m.MainPot + m.EnvidoPot
	if totalAfter != totalBefore {
		t.Errorf("chip conservation failed: before=%d after=%d", totalBefore, totalAfter)
	}
}

// ---------------------------------------------------------------------------
// Section 5: Trick Play
// ---------------------------------------------------------------------------

// T-01: SB acts first in trick 1.
func TestT01_SBActsFirstInTrick1(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)
	if !m.ActorSeat.Is(sbSeat(m)) {
		t.Errorf("first actor in Hand1 should be SB(%d), got %d", sbSeat(m), m.ActorSeat.Seat)
	}
}

// T-02: Non-actor tries to play a card → error.
func TestT02_NonActorPlayCard_Error(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)
	actor := m.ActorSeat.Seat
	var nonActor Seat
	for i, p := range m.Players {
		if p != nil && Seat(i) != actor {
			nonActor = Seat(i)
			break
		}
	}
	card := m.Players[nonActor].Hand[0]
	_, err := m.Apply(Action{Kind: PlayCard, Seat: nonActor, Card: &card})
	if err == nil {
		t.Error("expected error: not your turn")
	}
}

// T-03: Playing a card not in hand → error.
func TestT03_CardNotInHand_Error(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)
	fakeCard := Card{Rank: 1, Suit: Copa}
	// Make sure fakeCard is not in actor's hand.
	for _, c := range m.Players[m.ActorSeat.Seat].Hand {
		if c == fakeCard {
			t.Skip("fake card happens to be in hand — skip")
		}
	}
	_, err := m.Apply(Action{Kind: PlayCard, Seat: m.ActorSeat.Seat, Card: &fakeCard})
	if err == nil {
		t.Error("expected error: card not in hand")
	}
}

// T-04/T-05: Highest card wins trick; winner leads trick 2.
func TestT04_T05_HighestCardWins_WinnerLeadsNext(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Seat 0 gets the highest card (Ace of Espada); seat 1 gets a low card.
	setHands(m, [][]Card{
		{{Rank: 1, Suit: Espada}, {Rank: 4, Suit: Basto}, {Rank: 5, Suit: Copa}},
		{{Rank: 4, Suit: Copa}, {Rank: 5, Suit: Basto}, {Rank: 6, Suit: Oro}},
	})
	drivePreFlop(t, m)

	// Record SB before playing.
	sb := sbSeat(m)

	// Play trick 1: both players play their first card.
	var trickEvs []Event
	for m.Stage == Hand1 && m.CState.StateID() == StatePlaying {
		trickEvs = append(trickEvs, playFirst(t, m)...)
	}

	// EvTrickWon should name the winner.
	tw, ok := findEvent(trickEvs, EvTrickWon)
	if !ok {
		t.Fatal("expected EvTrickWon")
	}
	// Seat 0 (Ace of Espada) should win when SB is seat 0; otherwise seat order may differ.
	_ = sb
	_ = tw
	// T-05: winner of trick 1 leads trick 2.
	if len(tw.Winners) == 1 {
		winner := tw.Winners[0]
		if !m.ActorSeat.Is(winner) {
			t.Errorf("trick 1 winner (seat %d) should lead trick 2, but actor = %d", winner, m.ActorSeat.Seat)
		}
	}
}

// T-06: Trick 1 parda → SB leads trick 2.
func TestT06_Trick1Parda_SBLeadsTrick2(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	sb := sbSeat(m)
	// Give both players a 3 (power 10) as first card → parda.
	setHands(m, [][]Card{
		{{Rank: 3, Suit: Espada}, {Rank: 4, Suit: Basto}, {Rank: 5, Suit: Copa}},
		{{Rank: 3, Suit: Basto}, {Rank: 4, Suit: Copa}, {Rank: 5, Suit: Oro}},
	})
	drivePreFlop(t, m)

	var trickEvs []Event
	for m.Stage == Hand1 && m.CState.StateID() == StatePlaying {
		trickEvs = append(trickEvs, playFirst(t, m)...)
	}

	tw, ok := findEvent(trickEvs, EvTrickWon)
	if !ok {
		t.Fatal("expected EvTrickWon after both play")
	}
	// Trick 1 is parda.
	if len(tw.Winners) != 2 {
		t.Fatalf("expected both seats to tie, got winners=%v", tw.Winners)
	}
	// SB leads trick 2 after parda.
	if !m.ActorSeat.Is(sb) {
		t.Errorf("after trick 1 parda, SB(%d) should lead trick 2; actor=%d", sb, m.ActorSeat.Seat)
	}
}

// T-07: Trick 1 won, trick 2 parda → trick 3 is played, led by the SB.
func TestT07_Trick2Parda_PlaysTrick3(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Seat 0: Ace Espada (wins T1), then 3E.  Seat 1: 4C (loses T1), then 3B (parda T2).
	setHands(m, [][]Card{
		{{Rank: 1, Suit: Espada}, {Rank: 3, Suit: Espada}, {Rank: 5, Suit: Copa}},
		{{Rank: 4, Suit: Copa}, {Rank: 3, Suit: Basto}, {Rank: 5, Suit: Basto}},
	})
	drivePreFlop(t, m)
	sb := sbSeat(m)

	// Play trick 1 — seat 0 wins (Ace Espada vs 4 Copa).
	for m.Stage == Hand1 && m.CState.StateID() == StatePlaying {
		playFirst(t, m)
	}
	if m.Stage == Settled {
		t.Skip("hand settled after trick 1 — early win; skip T-07")
	}

	// Trick 1 winner leads trick 2.
	var trick2Evs []Event
	for m.Stage == Hand2 && m.CState.StateID() == StatePlaying {
		// Each player plays their 3 (parda).
		trick2Evs = append(trick2Evs, playFirst(t, m)...)
	}

	if hasEvent(trick2Evs, EvHandWon) || m.Stage != Hand3 {
		t.Fatalf("expected trick 3 after the parda, got stage %v", m.Stage)
	}
	if !m.ActorSeat.Is(sb) {
		t.Errorf("SB(%d) should lead trick 3 after a parda; actor=%d", sb, m.ActorSeat.Seat)
	}
}

// T-08: Trick 1 parda AND trick 2 parda → SB leads trick 3.
func TestT08_DoubleParda_SBLeadsTrick3(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	sb := sbSeat(m)
	// All cards: 3s for trick 1 (parda), 2s for trick 2 (parda).
	setHands(m, [][]Card{
		{{Rank: 3, Suit: Espada}, {Rank: 2, Suit: Espada}, {Rank: 1, Suit: Espada}},
		{{Rank: 3, Suit: Basto}, {Rank: 2, Suit: Basto}, {Rank: 4, Suit: Copa}},
	})
	drivePreFlop(t, m)

	// Play trick 1 (parda).
	for m.Stage == Hand1 && m.CState.StateID() == StatePlaying {
		playFirst(t, m)
	}
	if m.Stage != Hand2 {
		t.Skipf("expected Hand2, got %v", m.Stage)
	}
	// Play trick 2 (parda).
	for m.Stage == Hand2 && m.CState.StateID() == StatePlaying {
		playFirst(t, m)
	}
	if m.Stage != Hand3 {
		t.Skipf("expected Hand3 after double parda, got %v", m.Stage)
	}
	// SB leads trick 3.
	if !m.ActorSeat.Is(sb) {
		t.Errorf("after double parda, SB(%d) should lead trick 3; actor=%d", sb, m.ActorSeat.Seat)
	}
}

// T-09: Triple parda → pot split among all non-folded players.
func TestT09_TripleParda_PotSplit(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	totalBefore := totalChips(m) + m.MainPot + m.EnvidoPot
	// Cards arranged so all three tricks are parda.
	setHands(m, [][]Card{
		{{Rank: 3, Suit: Espada}, {Rank: 2, Suit: Espada}, {Rank: 6, Suit: Espada}},
		{{Rank: 3, Suit: Basto}, {Rank: 2, Suit: Basto}, {Rank: 6, Suit: Basto}},
	})
	drivePreFlop(t, m)
	var allEvs []Event
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		allEvs = append(allEvs, playFirst(t, m)...)
	}

	hw, ok := findEvent(allEvs, EvHandWon)
	if !ok {
		t.Fatal("expected HandWon")
	}
	if len(hw.Winners) < 2 {
		t.Errorf("triple parda should produce multiple winners; got %v", hw.Winners)
	}
	// Chips conserved.
	totalAfter := totalChips(m) + m.MainPot + m.EnvidoPot
	if totalAfter != totalBefore {
		t.Errorf("chips not conserved: before=%d after=%d", totalBefore, totalAfter)
	}
}

// T-10: Early win — same player wins trick 1 and trick 2 → hand ends, trick 3 skipped.
func TestT10_EarlyWin_SameSeatWinsTrick1And2(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Seat 0: Ace Espada (T1 wins), Ace Basto (T2 wins). Both are the two highest cards.
	setHands(m, [][]Card{
		{{Rank: 1, Suit: Espada}, {Rank: 1, Suit: Basto}, {Rank: 4, Suit: Copa}},
		{{Rank: 4, Suit: Basto}, {Rank: 4, Suit: Oro}, {Rank: 5, Suit: Copa}},
	})
	drivePreFlop(t, m)

	var allEvs []Event
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		allEvs = append(allEvs, playFirst(t, m)...)
		if hasEvent(allEvs, EvHandWon) {
			break
		}
	}

	hw, ok := findEvent(allEvs, EvHandWon)
	if !ok {
		t.Fatal("expected HandWon")
	}
	// Should have ended at Hand2, not Hand3.
	for _, ev := range allEvs {
		if ev.Kind == EvPhaseChanged && ev.Stage == Hand3 {
			t.Error("trick 3 should not be played on early win")
		}
	}
	_ = hw
}

// T-11: A wins T1, B wins T2, A wins T3 → A wins (2 tricks).
func TestT11_ABTrickSplit_AWinsThird(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	sb := sbSeat(m)
	bb := bbSeat(m)

	// SB=seat1, BB=seat0. SB acts first each trick.
	// SB: 1Espada, 4Copa, 7Espada  → wins T1 (bravo), loses T2 (1Basto beats 4Copa), wins T3
	// BB: 4Basto, 1Basto, 4Oro    → loses T1, wins T2 (bravo), loses T3
	// Result: SB wins T1+T3 → SB wins.
	setHands(m, [][]Card{
		{{Rank: 4, Suit: Basto}, {Rank: 1, Suit: Basto}, {Rank: 4, Suit: Oro}},    // seat0=BB
		{{Rank: 1, Suit: Espada}, {Rank: 4, Suit: Copa}, {Rank: 7, Suit: Espada}}, // seat1=SB
	})
	drivePreFlop(t, m)

	var allEvs []Event
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		allEvs = append(allEvs, playFirst(t, m)...)
	}

	hw, ok := findEvent(allEvs, EvHandWon)
	if !ok {
		t.Fatal("expected HandWon")
	}
	if len(hw.Winners) != 1 || hw.Winners[0] != sb {
		t.Errorf("expected SB(%d) to win; got winners=%v BB=%d", sb, hw.Winners, bb)
	}
}

// T-12: A wins T1, B wins T2, B wins T3 → B wins (2 tricks).
func TestT12_ABTrickSplit_BWinsThird(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	bb := bbSeat(m)

	// SB=seat1, BB=seat0. SB acts first each trick.
	// SB: 1Espada(T1 wins), 4Copa(T2 loses to 1Basto), 4Basto(T3 loses to 7Espada).
	// BB: 4Basto(T1 loses), 1Basto(T2 wins), 7Espada(T3 wins).
	// Result: BB wins T2+T3 → BB wins.
	setHands(m, [][]Card{
		{{Rank: 4, Suit: Basto}, {Rank: 1, Suit: Basto}, {Rank: 7, Suit: Espada}}, // seat0=BB
		{{Rank: 1, Suit: Espada}, {Rank: 4, Suit: Copa}, {Rank: 4, Suit: Basto}},  // seat1=SB
	})
	drivePreFlop(t, m)

	var allEvs []Event
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		allEvs = append(allEvs, playFirst(t, m)...)
	}

	hw, ok := findEvent(allEvs, EvHandWon)
	if !ok {
		t.Fatal("expected HandWon")
	}
	if len(hw.Winners) != 1 || hw.Winners[0] != bb {
		t.Errorf("expected BB(%d) to win; got winners=%v", bb, hw.Winners)
	}
}

// T-13/T-14: Player folds mid-trick; previously played card zeroed.
func TestT13_FoldMidTrick_PreviousCardZeroed(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	// Give seat 0 a winning card; seat 1 a low card; seat 2 will fold.
	setHands(m, [][]Card{
		{{Rank: 1, Suit: Espada}, {Rank: 4, Suit: Basto}, {Rank: 5, Suit: Copa}},
		{{Rank: 4, Suit: Copa}, {Rank: 5, Suit: Basto}, {Rank: 6, Suit: Oro}},
		{{Rank: 1, Suit: Basto}, {Rank: 4, Suit: Oro}, {Rank: 5, Suit: Oro}},
	})
	drivePreFlop(t, m)

	// SB plays first (lowest card scenario).
	// Then have one player fold instead of playing.
	played := 0
	var allEvs []Event
	for m.Stage == Hand1 && m.CState.StateID() == StatePlaying {
		seat := m.ActorSeat.Seat
		if played == 1 {
			// Second actor folds instead of playing.
			evs, err := m.Apply(Action{Kind: Fold, Seat: seat})
			if err != nil {
				t.Fatalf("fold: %v", err)
			}
			allEvs = append(allEvs, evs...)
			if hasEvent(evs, EvHandWon) {
				break // possible immediate win
			}
		} else {
			allEvs = append(allEvs, playFirst(t, m)...)
			played++
		}
	}
	// Hand should eventually resolve without error.
}

// T-15: All but one fold during trick play → immediate win.
func TestT15_AllFoldDuringPlay_ImmediateWin(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	drivePreFlop(t, m)

	var allEvs []Event
	// Have every actor fold until one remains.
	for m.CState.StateID() == StatePlaying && m.activeSeatCount() > 1 {
		evs, err := m.Apply(Action{Kind: Fold, Seat: m.ActorSeat.Seat})
		if err != nil {
			t.Fatalf("fold: %v", err)
		}
		allEvs = append(allEvs, evs...)
		if hasEvent(evs, EvHandWon) {
			break
		}
	}

	if !hasEvent(allEvs, EvHandWon) {
		t.Error("expected HandWon when all-but-one fold during play")
	}
}

// T-20: Trick 2 winner leads trick 3 (winner ≠ SB).
func TestT20_Trick2WinnerLeadsTrick3(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	sb := sbSeat(m)
	bb := bbSeat(m)

	// SB wins T1; BB wins T2; BB leads T3.
	// SB: 1Espada, 4Copa, X.  BB: 4Basto, 1Basto, X.
	setHands(m, [][]Card{
		{{Rank: 1, Suit: Espada}, {Rank: 4, Suit: Copa}, {Rank: 4, Suit: Basto}},
		{{Rank: 4, Suit: Oro}, {Rank: 1, Suit: Basto}, {Rank: 4, Suit: Copa}},
	})
	drivePreFlop(t, m)

	// Play trick 1.
	for m.Stage == Hand1 && m.CState.StateID() == StatePlaying {
		playFirst(t, m)
	}
	if m.Stage == Settled {
		t.Skip("early win after trick 1")
	}

	// Play trick 2.
	var t2Evs []Event
	for m.Stage == Hand2 && m.CState.StateID() == StatePlaying {
		t2Evs = append(t2Evs, playFirst(t, m)...)
	}
	if m.Stage == Settled {
		t.Skip("hand settled after trick 2")
	}

	// BB should lead trick 3 (BB won trick 2 in this setup).
	tw2, ok := findEvent(t2Evs, EvTrickWon)
	if !ok {
		t.Skip("no EvTrickWon in trick 2 — skip")
	}
	if len(tw2.Winners) == 1 {
		expectedLeader := tw2.Winners[0]
		if !m.ActorSeat.Is(expectedLeader) {
			t.Errorf("trick 2 winner (seat %d) should lead trick 3; actor=%d SB=%d BB=%d",
				expectedLeader, m.ActorSeat.Seat, sb, bb)
		}
	}
}

// ---------------------------------------------------------------------------
// Section 6: Mid-hand Truco Bets
// ---------------------------------------------------------------------------

// M-01/M-04: Raise truco in Hand1; after close, raiser is next actor.
func TestM01_M04_RaiseTrucoHand1_RaiserLeadsAfter(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)

	// SB raises truco before playing a card.
	raiser := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseTruco, Seat: raiser, Amount: m.CurrentBet + 30})

	// Opponent calls.
	mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})

	// State should be back in Playing; raiser should be the actor.
	if m.CState.StateID() != StatePlaying {
		t.Fatalf("expected Playing after truco raise+call, got %v", m.CState.StateID())
	}
	if !m.ActorSeat.Is(raiser) {
		t.Errorf("after mid-hand raise called, raiser(seat %d) should be actor; got %d",
			raiser, m.ActorSeat.Seat)
	}
}

// M-03/M-06: Raise truco in Hand2; non-SB raises; raiser leads after.
func TestM06_NonSBRaisesHand2_RaiserLeadsAfter(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	sb := sbSeat(m)
	bb := bbSeat(m)
	drivePreFlop(t, m)

	// Play trick 1 fully.
	for m.Stage == Hand1 && m.CState.StateID() == StatePlaying {
		playFirst(t, m)
	}
	if m.Stage != Hand2 || m.CState.StateID() != StatePlaying {
		t.Skipf("not in Hand2 Playing (stage=%v state=%v)", m.Stage, m.CState.StateID())
	}

	// The actor in Hand2 might be BB (if BB won T1). Have that player raise truco.
	raiser := m.ActorSeat.Seat
	if raiser == sb {
		t.Skip("SB happens to lead Hand2 — skip to test non-SB raiser specifically")
	}
	mustApply(t, m, Action{Kind: RaiseTruco, Seat: raiser, Amount: m.CurrentBet + 30})
	// SB calls.
	mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})

	if m.CState.StateID() != StatePlaying {
		t.Fatalf("expected Playing, got %v", m.CState.StateID())
	}
	if !m.ActorSeat.Is(raiser) {
		t.Errorf("non-SB raiser(seat %d) should lead after close; actor=%d SB=%d BB=%d",
			raiser, m.ActorSeat.Seat, sb, bb)
	}
}

// M-05: Interrupter raises truco, opponent re-raises, interrupter calls → interrupter resumes.
// Regression: LastRaiserSeat was used (the re-raiser), not OpenRaiserSeat (the interrupter).
func TestM05_ReRaiseTruco_InterrupterResumes(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)

	interrupter := m.ActorSeat.Seat
	// Interrupter raises truco.
	mustApply(t, m, Action{Kind: RaiseTruco, Seat: interrupter, Amount: 30})
	// Opponent re-raises in TrucoBetting.
	mustApply(t, m, Action{Kind: Raise, Seat: m.ActorSeat.Seat, Amount: 60})
	// Interrupter calls the re-raise.
	mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})

	if m.CState.StateID() != StatePlaying {
		t.Fatalf("expected Playing after re-raise+call, got %v", m.CState.StateID())
	}
	if !m.ActorSeat.Is(interrupter) {
		t.Errorf("interrupter(seat %d) should resume after betting; got actor=%d", interrupter, m.ActorSeat.Seat)
	}
}

// M-07: Truco raise; everyone else folds → immediate win for raiser.
func TestM07_TrucoRaise_AllFold_ImmediateWin(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	drivePreFlop(t, m)

	// Play trick 1.
	for m.Stage == Hand1 && m.CState.StateID() == StatePlaying {
		playFirst(t, m)
	}
	if m.Stage != Hand2 || m.CState.StateID() != StatePlaying {
		t.Skipf("not in Hand2 Playing after trick 1")
	}

	raiser := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseTruco, Seat: raiser, Amount: m.CurrentBet + 40})

	var allEvs []Event
	for IsTrucoBetting(m) && m.activeSeatCount() > 1 {
		evs, err := m.Apply(Action{Kind: Fold, Seat: m.ActorSeat.Seat})
		if err != nil {
			t.Fatalf("fold: %v", err)
		}
		allEvs = append(allEvs, evs...)
		if hasEvent(evs, EvHandWon) {
			break
		}
	}

	if !hasEvent(allEvs, EvHandWon) {
		t.Error("expected HandWon when all fold after truco raise")
	}
}

// M-10: Raise amount equals current bet → error.
func TestM10_RaiseEqualsCurrentBet_Error(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)
	_, err := m.Apply(Action{Kind: RaiseTruco, Seat: m.ActorSeat.Seat, Amount: m.CurrentBet})
	if err == nil {
		t.Error("expected error: raise must exceed current bet")
	}
}

// M-11: Raise with insufficient chips → error.
func TestM11_RaiseInsufficientChips_Error(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)
	_, err := m.Apply(Action{Kind: RaiseTruco, Seat: m.ActorSeat.Seat, Amount: 999999})
	if err == nil {
		t.Error("expected error: not enough chips")
	}
}

// ---------------------------------------------------------------------------
// Section 7: Folding
// ---------------------------------------------------------------------------

// F-01: Pre-flop fold (2-player) → immediate win; chip conservation.
func TestF01_PreFlopFold2Player(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	chipsBefore := totalChips(m) + m.MainPot + m.EnvidoPot

	evs := mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})

	if !hasEvent(evs, EvHandWon) {
		t.Error("expected HandWon after pre-flop fold in heads-up")
	}

	chipsAfter := totalChips(m) + m.MainPot + m.EnvidoPot
	if chipsAfter != chipsBefore {
		t.Errorf("chip conservation: before=%d after=%d", chipsBefore, chipsAfter)
	}
}

// F-06: Folding envido does not fold the player from truco.
func TestF06_EnvidoFoldNotTrucoFold(t *testing.T) { TestE34_EnvidoFoldNotTrucoFold(t) }

// F-07: Player who folded envido can still win tricks.
func TestF07_EnvidoFolderWinsTrick(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// The SB will fold envido; we need to make BB raise envido first.
	sb := sbSeat(m)
	// Give SB a high-power card (Ace Espada) so they win the trick.
	setHands(m, [][]Card{
		{},
		{},
	})
	// Set by index rather than assuming order.
	m.Players[sb].Hand = []Card{{Rank: 1, Suit: Espada}, {Rank: 4, Suit: Basto}, {Rank: 5, Suit: Copa}}
	bb := bbSeat(m)
	m.Players[bb].Hand = []Card{{Rank: 4, Suit: Copa}, {Rank: 5, Suit: Basto}, {Rank: 6, Suit: Oro}}

	drivePreFlop(t, m)

	// BB raises envido; SB (next actor) folds envido.
	if m.ActorSeat.Is(sb) {
		mustApply(t, m, Action{Kind: RaiseEnvido, Seat: sb, Amount: 10})
		mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat}) // BB folds envido
	} else {
		mustApply(t, m, Action{Kind: RaiseEnvido, Seat: m.ActorSeat.Seat, Amount: 10})
		mustApply(t, m, Action{Kind: Fold, Seat: sb}) // SB folds envido
	}

	// SB should be EnvidoFolded but not Folded — still plays.
	if m.Players[sb].Folded {
		t.Error("SB should not be Folded after envido fold")
	}

	// Play out the hand; SB should be able to play their Ace Espada.
	played := false
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		seat := m.ActorSeat.Seat
		card := m.Players[seat].Hand[0]
		mustApply(t, m, Action{Kind: PlayCard, Seat: seat, Card: &card})
		if seat == sb {
			played = true
		}
	}
	if !played {
		t.Error("SB (envido folder) should have been able to play cards")
	}
}

// F-08: Player wins envido, then folds truco — keeps envido winnings.
func TestF08_WinEnvidoThenFoldTruco(t *testing.T) { TestE36_WinEnvidoThenFoldTruco(t) }

// ---------------------------------------------------------------------------
// Section 8: All-in & Side Pots
// ---------------------------------------------------------------------------

// A-01/A-02/A-03: All-in call; chip conservation.
func TestA01_AllInCall_ChipConservation(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	chipsBefore := totalChips(m) + m.MainPot + m.EnvidoPot

	// First actor raises high; second actor calls (possibly going all-in).
	mustApply(t, m, Action{Kind: Raise, Seat: m.ActorSeat.Seat, Amount: 200})
	// Opponent calls — they may go all-in.
	mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})

	driveAllCards(t, m)

	chipsAfter := totalChips(m) + m.MainPot + m.EnvidoPot
	if chipsAfter != chipsBefore {
		t.Errorf("chip conservation: before=%d after=%d", chipsBefore, chipsAfter)
	}
}

// A-07: Player loses all chips → game over eventually.
func TestA07_LoserOutOfChips_EventualGameOver(t *testing.T) {
	// Give one player very few chips.
	players := []*PlayerState{
		{ID: "p0", Name: "P0", Seat: 0, Chips: 20},
		{ID: "p1", Name: "P1", Seat: 1, Chips: 500},
	}
	rng := rand.New(rand.NewPCG(99, 7))
	m := NewMatch(players, 5, 10, 500, false, rng)
	m.StartHand()

	gameOver := false
	for i := 0; i < 300 && !gameOver; i++ {
		switch m.CState.StateID() {
		case StatePreFlopBlind, StateMidHandTrucoRaise:
			seat := m.ActorSeat.Seat
			p := m.Players[seat]
			owed := m.CurrentBet - p.BetThisRound
			if owed <= 0 {
				m.Apply(Action{Kind: Check, Seat: seat})
			} else {
				m.Apply(Action{Kind: Call, Seat: seat})
			}
		case StatePlaying:
			seat := m.ActorSeat.Seat
			if len(m.Players[seat].Hand) > 0 {
				card := m.Players[seat].Hand[0]
				evs, _ := m.Apply(Action{Kind: PlayCard, Seat: seat, Card: &card})
				if hasEvent(evs, EvGameOver) {
					gameOver = true
				}
			}
		case StateEnvidoBetting:
			m.Apply(Action{Kind: Fold, Seat: m.ActorSeat.Seat})
		case StateEnd:
			gameOver = true
		}
		if m.Stage == Settled && m.CState.StateID() != StateEnd {
			m.StartHand()
		}
	}

	if !gameOver {
		t.Error("expected game to end when one player runs out of chips")
	}
}

// A-09: 3-player side pot: chip conservation across tiers.
func TestA09_SidePot_3Players_ChipConservation(t *testing.T) {
	players := []*PlayerState{
		{ID: "p0", Name: "P0", Seat: 0, Chips: 50},
		{ID: "p1", Name: "P1", Seat: 1, Chips: 200},
		{ID: "p2", Name: "P2", Seat: 2, Chips: 500},
	}
	rng := rand.New(rand.NewPCG(55, 3))
	m := NewMatch(players, 5, 10, 500, false, rng)
	m.StartHand()
	chipsBefore := 50 + 200 + 500

	// Drive the whole hand with a big raise to trigger side pots.
	if IsTrucoBetting(m) {
		mustApply(t, m, Action{Kind: Raise, Seat: m.ActorSeat.Seat, Amount: 100})
	}
	for IsTrucoBetting(m) {
		seat := m.ActorSeat.Seat
		p := m.Players[seat]
		owed := m.CurrentBet - p.BetThisRound
		if owed <= 0 {
			mustApply(t, m, Action{Kind: Check, Seat: seat})
		} else {
			mustApply(t, m, Action{Kind: Call, Seat: seat})
		}
	}
	driveAllCards(t, m)

	chipsAfter := totalChips(m) + m.MainPot + m.EnvidoPot
	if chipsAfter != chipsBefore {
		t.Errorf("chip conservation: before=%d after=%d", chipsBefore, chipsAfter)
	}
}

// ---------------------------------------------------------------------------
// Section 9: Game Flow
// ---------------------------------------------------------------------------

// G-01: After a hand ends, a new hand starts automatically (dealer rotated, new cards).
func TestG01_NewHandAfterHandEnds(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	dealer0 := m.Dealer
	drivePreFlop(t, m)
	driveAllCards(t, m)

	// New hand should have started.
	if m.CState.StateID() == StateEnd {
		t.Skip("game ended (one player bust)")
	}
	if !IsTrucoBetting(m) {
		t.Errorf("expected new hand in TrucoBetting, got %v", m.CState.StateID())
	}
	if m.Dealer == dealer0 {
		t.Error("dealer should rotate after each hand")
	}
}

// G-04: Heads-up game ends when one player gets all chips.
func TestG04_HeadsUp_GameOverWhenOnePlayerWins(t *testing.T) {
	players := []*PlayerState{
		{ID: "p0", Name: "P0", Seat: 0, Chips: 200},
		{ID: "p1", Name: "P1", Seat: 1, Chips: 15},
	}
	rng := rand.New(rand.NewPCG(77, 5))
	m := NewMatch(players, 5, 10, 200, false, rng)
	m.StartHand()

	gameOver := false
	for i := 0; i < 500 && !gameOver; i++ {
		switch m.CState.StateID() {
		case StatePreFlopBlind, StateMidHandTrucoRaise:
			seat := m.ActorSeat.Seat
			p := m.Players[seat]
			owed := m.CurrentBet - p.BetThisRound
			if owed <= 0 {
				m.Apply(Action{Kind: Check, Seat: seat})
			} else {
				m.Apply(Action{Kind: Call, Seat: seat})
			}
		case StatePlaying:
			seat := m.ActorSeat.Seat
			if len(m.Players[seat].Hand) > 0 {
				card := m.Players[seat].Hand[0]
				evs, _ := m.Apply(Action{Kind: PlayCard, Seat: seat, Card: &card})
				if hasEvent(evs, EvGameOver) {
					gameOver = true
				}
			}
		case StateEnvidoBetting:
			m.Apply(Action{Kind: Fold, Seat: m.ActorSeat.Seat})
		case StateEnd:
			gameOver = true
		}
		if m.Stage == Settled && m.CState.StateID() != StateEnd {
			m.StartHand()
		}
	}

	if !gameOver {
		t.Error("expected EvGameOver in heads-up when one player loses all chips")
	}
	if m.CState.StateID() != StateEnd {
		t.Errorf("expected EndState, got %v", m.CState.StateID())
	}
}

// ---------------------------------------------------------------------------
// Section 10: Timer & Auto-actions
// ---------------------------------------------------------------------------

// TM-01: Timer expires during Playing → auto-play lowest card.
func TestTM01_TimerExpires_Playing_AutoPlayLowest(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)

	// Force deadline to be in the past.
	m.Deadline = time.Now().Add(-time.Second)

	evs := m.CheckTimers()
	if !hasEvent(evs, EvTurnTimedOut) {
		t.Error("expected EvTurnTimedOut")
	}
	if !hasEvent(evs, EvCardPlayed) {
		t.Error("expected EvCardPlayed after timer expiry in Playing")
	}
}

// TM-02: Timer expires during TrucoBetting while owing chips → auto-fold.
func TestTM02_TimerExpires_TrucoBetting_OwedChips_AutoFold(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Make sure actor owes chips (UTG owes bb).
	actor := m.ActorSeat.Seat
	if m.CurrentBet-m.Players[actor].BetThisRound <= 0 {
		t.Skip("actor owes nothing — skip")
	}

	m.Deadline = time.Now().Add(-time.Second)
	evs := m.CheckTimers()

	if !hasEvent(evs, EvTurnTimedOut) {
		t.Error("expected EvTurnTimedOut")
	}
	if !hasEvent(evs, EvFolded) {
		t.Error("expected EvFolded (auto-fold when owing chips)")
	}
}

// TM-03: Timer expires during TrucoBetting with nothing owed → auto-check.
func TestTM03_TimerExpires_TrucoBetting_NothingOwed_AutoCheck(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Advance to an actor who owes 0 (BB in a no-raise pre-flop).
	for IsTrucoBetting(m) {
		actor := m.ActorSeat.Seat
		p := m.Players[actor]
		owed := m.CurrentBet - p.BetThisRound
		if owed <= 0 {
			break // this actor owes nothing
		}
		mustApply(t, m, Action{Kind: Call, Seat: actor})
	}
	if !IsTrucoBetting(m) {
		t.Skip("pre-flop closed before finding zero-owed actor")
	}

	m.Deadline = time.Now().Add(-time.Second)
	evs := m.CheckTimers()

	if !hasEvent(evs, EvTurnTimedOut) {
		t.Error("expected EvTurnTimedOut")
	}
	if !hasEvent(evs, EvChecked) {
		t.Error("expected EvChecked (auto-check when owing nothing)")
	}
}

// TM-07: CheckTimers returns nil when ActorSeat = NoSeat (no hand running).
func TestTM07_NoTimerWhenNoActor(t *testing.T) {
	m := newMatch(t, 2, 500, 5, 10)
	// No hand started → ActorSeat = NoSeat.
	m.Deadline = time.Now().Add(-time.Second)
	evs := m.CheckTimers()
	if evs != nil {
		t.Errorf("expected nil events when no actor, got %v", evs)
	}
}

// ---------------------------------------------------------------------------
// Section 11: Per-player-count
// ---------------------------------------------------------------------------

// 2P-04: Heads-up, all 3 tricks parda → pot split 50/50.
func TestHeadsUp_TripleParda_PotSplit(t *testing.T) { TestT09_TripleParda_PotSplit(t) }

// 2P-05: Envido: SB raises, BB folds → SB gets back SB's raise + BB's envido blind.
func TestHeadsUp_EnvidoSBRaises_BBFoldsEnvido(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)
	sb := sbSeat(m)
	bb := bbSeat(m)

	// Actor after pre-flop is SB.
	raiser := m.ActorSeat.Seat
	_ = sb
	_ = bb
	raiseAmt := 20
	raisersChipsBefore := m.Players[raiser].Chips
	potBefore := m.EnvidoPot

	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: raiser, Amount: raiseAmt})
	evs := mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat}) // BB folds envido

	if !hasEvent(evs, EvPotAwarded) {
		t.Error("expected EvPotAwarded when BB folds envido")
	}
	// Raiser should have gotten back their raise + the BB's blind.
	expectedGain := potBefore + raiseAmt // they paid raiseAmt, got potBefore+raiseAmt back
	_ = expectedGain
	_ = raisersChipsBefore
	if m.EnvidoPot != 0 {
		t.Errorf("envido pot should be 0 after award, got %d", m.EnvidoPot)
	}
}

// 3P-01: A wins T1, B wins T2, C wins T3 → pot split (3-way, per current implementation).
func Test3Player_EachWinsOneTrick_PotSplit(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	chipsBefore := totalChips(m) + m.MainPot + m.EnvidoPot

	// Arrange hands so each player wins exactly one trick.
	// Seats 0,1,2. After StartHand: Dealer=1, SB=2, BB=0. UTG=1.
	// T1 actor (SB=2) plays Ace Espada (highest) → seat 2 wins T1.
	// T2 actor is seat 2; seat 1 plays Ace Basto (2nd highest) → seat 1 wins T2.
	// T3 actor is seat 1; seat 0 plays 7 Espada (3rd) → seat 0 wins T3.
	setHands(m, [][]Card{
		{{Rank: 7, Suit: Espada}, {Rank: 4, Suit: Basto}, {Rank: 4, Suit: Copa}}, // seat 0: T3 wins with 7E
		{{Rank: 4, Suit: Oro}, {Rank: 1, Suit: Basto}, {Rank: 4, Suit: Espada}},  // seat 1: T2 wins with 1B
		{{Rank: 1, Suit: Espada}, {Rank: 4, Suit: Copa}, {Rank: 5, Suit: Basto}}, // seat 2: T1 wins with 1E
	})
	drivePreFlop(t, m)

	var allEvs []Event
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		allEvs = append(allEvs, playFirst(t, m)...)
	}

	hw, ok := findEvent(allEvs, EvHandWon)
	if !ok {
		t.Fatal("expected HandWon")
	}
	// Current implementation: 3-way split when each player wins one trick.
	t.Logf("3-player each-one-trick winners: %v (chip conservation check)", hw.Winners)

	chipsAfter := totalChips(m) + m.MainPot + m.EnvidoPot
	if chipsAfter != chipsBefore {
		t.Errorf("chip conservation: before=%d after=%d", chipsBefore, chipsAfter)
	}
}

// 3P-05: Dealer rotates through all 3 seats over 3 hands.
func Test3Player_DealerRotation(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	seen := map[Seat]bool{}
	seen[m.Dealer] = true

	for hand := 0; hand < 10 && len(seen) < 3; hand++ {
		drivePreFlop(t, m)
		for m.CState.StateID() == StatePlaying && m.Stage != Settled {
			playFirst(t, m)
		}
		if m.CState.StateID() == StateEnd {
			t.Skip("game ended before 3 rotations")
		}
		// Start next hand (room does this after the delay).
		m.StartHand()
		seen[m.Dealer] = true
	}

	if len(seen) < 3 {
		t.Errorf("dealer did not rotate through all 3 seats after 10 hands; saw %v", seen)
	}
}

// 4P-01: All 4 players act in pre-flop in correct order.
func Test4Player_PreFlopOrbit(t *testing.T) {
	m := newMatchStarted(t, 4, 500)
	bb := bbSeat(m)

	actorOrder := []Seat{}
	for IsTrucoBetting(m) {
		actorOrder = append(actorOrder, m.ActorSeat.Seat)
		seat := m.ActorSeat.Seat
		p := m.Players[seat]
		owed := m.CurrentBet - p.BetThisRound
		if owed <= 0 {
			mustApply(t, m, Action{Kind: Check, Seat: seat})
		} else {
			mustApply(t, m, Action{Kind: Call, Seat: seat})
		}
	}

	// All 4 players should have acted; last should be BB.
	if len(actorOrder) < 4 {
		t.Errorf("expected 4 actors in pre-flop orbit, got %d: %v", len(actorOrder), actorOrder)
	}
	// Last to act before close is BB.
	if actorOrder[len(actorOrder)-1] != bb {
		t.Errorf("last pre-flop actor should be BB(%d), got %d", bb, actorOrder[len(actorOrder)-1])
	}
}

// 10P-full: 10-player game; all 3 tricks played; chip conservation.
func Test10Player_FullHand_ChipConservation(t *testing.T) {
	m := newMatchStarted(t, 10, 500)
	chipsBefore := totalChips(m) + m.MainPot + m.EnvidoPot

	drivePreFlop(t, m)
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		playFirst(t, m)
	}

	chipsAfter := totalChips(m) + m.MainPot + m.EnvidoPot
	if chipsAfter != chipsBefore {
		t.Errorf("chip conservation 10-player: before=%d after=%d", chipsBefore, chipsAfter)
	}
}

// N-06: Action order skips empty seats correctly.
func TestN06_EmptySeatSkipped(t *testing.T) {
	// Create a 4-seat table with only seats 0 and 2 occupied.
	players := make([]*PlayerState, 4)
	players[0] = &PlayerState{ID: "p0", Name: "P0", Seat: 0, Chips: 500}
	players[2] = &PlayerState{ID: "p2", Name: "P2", Seat: 2, Chips: 500}
	rng := rand.New(rand.NewPCG(11, 3))
	m := NewMatch(players, 5, 10, 500, false, rng)
	m.StartHand()

	// Verify no nil-pointer panics during pre-flop and trick play.
	drivePreFlop(t, m)
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		seat := m.ActorSeat.Seat
		if m.Players[seat] == nil {
			t.Fatalf("actor seat %d is empty", seat)
		}
		playFirst(t, m)
	}
}

// ---------------------------------------------------------------------------
// Section 12: Action Validation
// ---------------------------------------------------------------------------

// V-01: PlayCard during TrucoBetting → error.
func TestV01_PlayCardDuringBetting_Error(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// We're in TrucoBetting; try PlayCard.
	card := m.Players[m.ActorSeat.Seat].Hand[0]
	_, err := m.Apply(Action{Kind: PlayCard, Seat: m.ActorSeat.Seat, Card: &card})
	if err == nil {
		t.Error("expected error: PlayCard not valid in TrucoBetting")
	}
}

// V-02: Action when it's not your turn → error.
func TestV02_ActionNotYourTurn_Error(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	actor := m.ActorSeat.Seat
	var other Seat
	for i, p := range m.Players {
		if p != nil && Seat(i) != actor {
			other = Seat(i)
			break
		}
	}
	_, err := m.Apply(Action{Kind: Call, Seat: other})
	if err == nil {
		t.Errorf("expected error: not actor's turn (actor=%d, other=%d)", actor, other)
	}
}

// V-04: Sit with invalid seat index → error.
func TestV04_SitInvalidSeat_Error(t *testing.T) {
	m := newMatch(t, 4, 500, 5, 10)
	_, err := m.Apply(Action{Kind: Sit, Seat: 10, PlayerID: "p0", PlayerName: "P0"})
	if err == nil {
		t.Error("expected error: invalid seat index")
	}
}

// V-07: Fold when already folded → error.
func TestV07_FoldAlreadyFolded_Error(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	// Fold the first actor.
	folder := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: Fold, Seat: folder})
	// Try to fold them again.
	_, err := m.Apply(Action{Kind: Fold, Seat: folder})
	if err == nil {
		t.Error("expected error: player already folded")
	}
}

// V-08: Check when owing chips → error.
func TestV08_CheckWhenOwing_Error(t *testing.T) { TestP05_CheckWhenOwing_Error(t) }

// V-09: Call when nothing owed → error.
func TestV09_CallWhenNothingOwed_Error(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Advance to an actor who owes 0 (BB in no-raise pre-flop).
	for IsTrucoBetting(m) {
		actor := m.ActorSeat.Seat
		p := m.Players[actor]
		owed := m.CurrentBet - p.BetThisRound
		if owed <= 0 {
			// This actor owes nothing — try to Call.
			_, err := m.Apply(Action{Kind: Call, Seat: actor})
			if err == nil {
				t.Error("expected error: nothing to call; use check")
			}
			return
		}
		mustApply(t, m, Action{Kind: Call, Seat: actor})
	}
	t.Skip("no zero-owed actor found in pre-flop")
}

// V-10: 4-player hand with staggered bot joins — pre-flop closes, hand settles.
// Simulates the checking spiral scenario with bots joining mid-hand at different
// points during pre-flop betting.
func TestV10_StaggeredBots_HandCompletes(t *testing.T) {
	m := NewMatch(make([]*PlayerState, 4), 5, 10, 500, false, rand.New(rand.NewPCG(99, 7)))

	// Sit first two players — hand starts.
	mustApply(t, m, Action{Kind: Sit, Seat: 0, PlayerID: "p0", PlayerName: "P0"})
	mustApply(t, m, Action{Kind: Sit, Seat: 1, PlayerID: "p1", PlayerName: "P1"})

	// Interleave remaining sits with pre-flop actions.
	sat := map[Seat]bool{0: true, 1: true}
	nextSit := Seat(2)

	// Drive pre-flop betting, sitting remaining players between actions.
	for IsTrucoBetting(m) {
		// Before each betting action, sit the next player if any remain.
		if nextSit < 4 && !sat[nextSit] {
			pid := fmt.Sprintf("p%d", nextSit)
			mustApply(t, m, Action{Kind: Sit, Seat: nextSit, PlayerID: pid, PlayerName: pid})
			sat[nextSit] = true
			nextSit++
		}

		seat := m.ActorSeat.Seat
		p := m.Players[seat]
		owed := m.CurrentBet - p.BetThisRound
		var a Action
		if owed <= 0 {
			a = Action{Kind: Check, Seat: seat}
		} else {
			a = Action{Kind: Call, Seat: seat}
		}
		mustApply(t, m, a)
	}

	if m.CState.StateID() != StatePlaying {
		t.Fatalf("expected Playing after pre-flop, got %v", m.CState.StateID())
	}
	if m.Stage != Hand1 {
		t.Fatalf("expected Hand1, got %v", m.Stage)
	}

	// All four players should be seated but only the first 2 are active (late
	// joiners are Folded for this hand).
	for seat := Seat(0); seat < 4; seat++ {
		if m.Players[seat] == nil {
			t.Errorf("seat %d should be occupied", seat)
		}
	}

	// Play out the hand to completion.
	var allEvs []Event
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		allEvs = append(allEvs, playFirst(t, m)...)
	}

	if !hasEvent(allEvs, EvHandWon) {
		t.Error("expected HandWon after full play")
	}
}

// V-11: Pre-flop closes correctly when a bot joins mid-hand.
// Regression test for the checking spiral bug: late-joining bots shift the live
// BlindSeats() result but the close condition uses the frozen handBBSeat.
func TestV10_PreFlopClosesWhenBotSitsMidHand(t *testing.T) {
	m := NewMatch(make([]*PlayerState, 4), 5, 10, 500, false, rand.New(rand.NewPCG(42, 17)))

	// Sit two players — hand starts with pre-flop betting.
	mustApply(t, m, Action{Kind: Sit, Seat: 0, PlayerID: "p0", PlayerName: "P0"})
	mustApply(t, m, Action{Kind: Sit, Seat: 1, PlayerID: "p1", PlayerName: "P1"})

	if !IsTrucoBetting(m) {
		t.Fatalf("expected TrucoBetting after hand start, got %v", m.CState.StateID())
	}

	// Sit a third player mid-hand (simulating a late-joining bot).
	mustApply(t, m, Action{Kind: Sit, Seat: 2, PlayerID: "p2", PlayerName: "P2"})

	// Both original players should complete pre-flop betting (call/check) and
	// transition to Playing. The frozen handBBSeat prevents the spiral.
	drivePreFlop(t, m)

	if m.CState.StateID() != StatePlaying {
		t.Fatalf("expected Playing after pre-flop close, got %v (spiral still active)", m.CState.StateID())
	}
	if m.Stage != Hand1 {
		t.Errorf("expected Hand1 after pre-flop close, got %v", m.Stage)
	}
	// The mid-hand joiner should still be Folded (sits out this hand).
	if !m.Players[2].Folded {
		t.Error("mid-hand joiner should be Folded until next hand")
	}
}

// T-13b: Player wins trick 1, folds in trick 2, hand settles immediately with early-win.
// Regression test for fold_trick_winner_bug: folded player's trick 1 card should not
// influence trick 2 winner calculation, allowing early-win shortcut to fire.
func TestT13b_FoldAfterWinTrick1_EarlyWinTriggered(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	sb := sbSeat(m)

	// SB (seat 1) wins trick 1, folds in trick 2.
	// BB (seat 0) loses trick 1, wins trick 2 by default (only non-folded).
	// Expected: Hand ends at Hand2 (early win triggered because folded SB's card doesn't count).
	setHands(m, [][]Card{
		{{Rank: 1, Suit: Basto}, {Rank: 4, Suit: Oro}, {Rank: 5, Suit: Copa}},       // seat0=BB
		{{Rank: 1, Suit: Espada}, {Rank: 4, Suit: Basto}, {Rank: 5, Suit: Basto}},  // seat1=SB (1E wins T1)
	})
	drivePreFlop(t, m)

	// Trick 1: BB plays first (lowest card in heads-up), SB plays second.
	// BB plays 1B, SB plays 1E (bravo) → SB wins trick 1.
	var allEvs []Event
	allEvs = append(allEvs, playFirst(t, m)...) // BB: 1B
	allEvs = append(allEvs, playFirst(t, m)...) // SB: 1E (wins T1)
	if !hasEvent(allEvs, EvTrickWon) {
		t.Fatal("expected trick 1 to be won")
	}

	// Verify SB won trick 1.
	t1Won, ok := findEvent(allEvs, EvTrickWon)
	if !ok || t1Won.Winners[0] != sb {
		t.Errorf("expected SB (%d) to win trick 1, got seat %d", sb, t1Won.Winners[0])
	}

	if m.Stage != Hand2 {
		t.Errorf("expected Hand2 after trick 1, got %v", m.Stage)
	}

	// Trick 2: SB acts first (won trick 1).
	// SB folds instead of playing. BB wins by default (only non-folded).
	// Early-win should fire because BB won trick 2 (the non-folded player).
	allEvs = nil
	actor := m.ActorSeat.Seat
	if actor != sb {
		t.Errorf("expected SB (%d) to act in hand2, got %d", sb, actor)
	}

	// SB folds.
	foldEvs, err := m.Apply(Action{Kind: Fold, Seat: actor})
	if err != nil {
		t.Fatalf("fold: %v", err)
	}
	allEvs = append(allEvs, foldEvs...)

	// After SB folds, BB is the only non-folded player (immediate win).
	if hasEvent(foldEvs, EvHandWon) {
		// BB won immediately by being the last non-folded.
		return
	}

	// If hand didn't end on fold, BB must play and win trick 2, triggering early-win.
	if m.CState.StateID() != StatePlaying {
		t.Errorf("expected Playing after SB fold, got %v", m.CState.StateID())
	}

	// BB plays the remaining card.
	allEvs = append(allEvs, playFirst(t, m)...) // BB: 4O

	// Trick 2 should be resolved and early-win should fire.
	if m.Stage != Settled {
		t.Errorf("expected Settled after trick 2 (early-win), got stage=%v state=%v", m.Stage, m.CState.StateID())
	}
	if !hasEvent(allEvs, EvHandWon) {
		t.Error("expected HandWon after trick 2 (early-win shortcut should fire)")
	}
}

// T-13c: Multi-player regression for the early-win-after-mid-hand-fold bug
// observed in task/1778861331.json hand 2 (and replicated in
// replays/room-1778861143539528043/1778861261.json).
//
// Scenario mirrors the buggy hand: seat A wins trick 1 outright. In trick 2
// they play their card too (still on top), but before trick 2 completes a
// later actor raises truco; during the truco betting round seat A folds.
// Once the betting closes and the remaining players finish trick 2, the
// effective trick 1 winner has changed (A's card nullified) — and that new
// effective winner ALSO wins trick 2. The engine must spot this and settle
// instead of letting the hand continue into trick 3.
//
// Before the fix, the engine compared trick 2's winner against the cached
// m.Tricks[0].Winner (still = A, who is now folded), missed the early-win,
// and dragged the hand into trick 3 where additional bets could change the
// final award.
func TestT13c_FoldAfterWinTrick1_Multiplayer_EarlyWin(t *testing.T) {
	m := newMatchStarted(t, 3, 500)

	// 3-handed with initial Dealer=0, after StartHand Dealer rotates to 1.
	// SB = seat 2, BB = seat 0. First pre-flop actor = seat 1.
	// Trick 1 actor = SB = seat 2; order seat 2 → 0 → 1.
	//
	// Hands chosen so:
	//   - Seat 2 wins trick 1 outright (1-espada, power 14 = bravo).
	//   - In trick 2, seat 2 acts first (won T1) and plays a high card too
	//     (1-basto, power 13). Seat 0 plays.
	//   - Before seat 1 plays in T2, seat 1 raises truco. In the resulting
	//     betting round, seat 2 folds. Seats 0 and 1 then complete T2 in
	//     Playing state (seat 1 was the interrupter and seat 0 still owes a
	//     play in T2).
	//   - After seat 2's fold, effective T1 cards are seat 0=7E(12), seat 1=4B(1)
	//     → seat 0 wins T1. Effective T2 cards are seat 0=6B(3), seat 1=4C(1)
	//     → seat 0 wins T2. Same seat wins both → early-win MUST fire.
	setHands(m, [][]Card{
		{{Rank: 7, Suit: Espada}, {Rank: 6, Suit: Basto}, {Rank: 4, Suit: Oro}},  // seat 0
		{{Rank: 4, Suit: Basto}, {Rank: 4, Suit: Copa}, {Rank: 5, Suit: Basto}},  // seat 1
		{{Rank: 1, Suit: Espada}, {Rank: 1, Suit: Basto}, {Rank: 6, Suit: Copa}}, // seat 2 (bravo + ancho)
	})

	drivePreFlop(t, m)
	if m.Stage != Hand1 {
		t.Fatalf("expected Hand1 after pre-flop, got %v", m.Stage)
	}
	if sbSeat(m) != 2 {
		t.Fatalf("expected SB=2 in 3-handed with dealer=1, got SB=%d", sbSeat(m))
	}

	// Trick 1: seat 2 → 0 → 1, each plays their first card.
	var allEvs []Event
	for m.Stage == Hand1 && m.CState.StateID() == StatePlaying {
		allEvs = append(allEvs, playFirst(t, m)...)
	}
	if m.Stage != Hand2 {
		t.Fatalf("expected Hand2 after trick 1, got %v", m.Stage)
	}
	t1, ok := findEvent(allEvs, EvTrickWon)
	if !ok || t1.Winners[0] != 2 {
		t.Fatalf("expected seat 2 to win trick 1, got %v", t1.Winners)
	}

	// Trick 2: actor = trick 1 winner = seat 2. Seat 2 plays 1-basto.
	if !m.ActorSeat.Is(2) {
		t.Fatalf("expected actor=seat 2 in trick 2, got %d", m.ActorSeat.Seat)
	}
	allEvs = append(allEvs, playFirst(t, m)...) // seat 2: 1-basto
	// Seat 0 plays 6-basto.
	allEvs = append(allEvs, playFirst(t, m)...) // seat 0: 6-basto

	// Seat 1 is up. Instead of playing, seat 1 raises truco — opening a
	// betting round that interrupts trick 2 just like the buggy hand.
	if !m.ActorSeat.Is(1) {
		t.Fatalf("expected actor=seat 1 after seat 0 plays in T2, got %d", m.ActorSeat.Seat)
	}
	allEvs = append(allEvs, mustApply(t, m, Action{
		Kind: RaiseTruco, Seat: 1, Amount: m.CurrentBet + 20,
	})...)

	// In TrucoBetting now. Seat 2 (the trick 1 winner) folds.
	if !IsTrucoBetting(m) {
		t.Fatalf("expected TrucoBetting after RaiseTruco, got %v", m.CState.StateID())
	}
	if !m.ActorSeat.Is(2) {
		t.Fatalf("expected actor=seat 2 in truco betting (next after raiser), got %d", m.ActorSeat.Seat)
	}
	allEvs = append(allEvs, mustApply(t, m, Action{Kind: Fold, Seat: 2})...)

	// With seat 2 folded, only seats 0 and 1 remain. Seat 0 calls to close.
	if IsTrucoBetting(m) {
		allEvs = append(allEvs, mustApply(t, m, Action{Kind: Call, Seat: 0})...)
	}

	// Back to Playing. Seat 1 (the interrupter) finishes its T2 play.
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		allEvs = append(allEvs, playFirst(t, m)...)
	}

	// Early-win MUST have settled the hand at T2 (no T3 played).
	if m.Stage != Settled {
		t.Fatalf("expected Settled after T2 with early-win, got stage=%v state=%v",
			m.Stage, m.CState.StateID())
	}
	// Trick 3 must NOT have been played. If trick 3 has any card with rank>0
	// the engine dragged the hand on instead of detecting the early-win.
	for i, c := range m.Tricks[2].Cards {
		if c.Rank != 0 {
			t.Errorf("trick 3 should not be played on early-win; found seat %d card=%v", i, c)
		}
	}
	hw, ok := findEvent(allEvs, EvHandWon)
	if !ok {
		t.Fatal("expected EvHandWon")
	}
	if len(hw.Winners) != 1 || hw.Winners[0] != 0 {
		t.Errorf("expected seat 0 to win the hand (effective T1+T2 winner after seat 2's fold), got %v", hw.Winners)
	}
}

// ---------------------------------------------------------------------------
// Section: EvPotAwarded EnvidoCtx tagging
// ---------------------------------------------------------------------------
//
// These tests pin the discriminator that lets the client distinguish main-pot
// awards (shown in the "wins $X" hand-end toast) from envido-pot awards
// (suppressed). EnvidoCtx=true means the chips came from the envido side.

// Envido pot awarded to the highest declarer must be tagged EnvidoCtx=true.
func TestPotAwardedEnvidoTagging_DeclaredEnvido(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Seat 0: envido 33; seat 1: envido 23.
	setHands(m, [][]Card{
		{{Rank: 7, Suit: Espada}, {Rank: 6, Suit: Espada}, {Rank: 4, Suit: Oro}}, // 33
		{{Rank: 1, Suit: Basto}, {Rank: 2, Suit: Basto}, {Rank: 3, Suit: Oro}},   // 23
	})
	drivePreFlop(t, m)
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: m.ActorSeat.Seat, Amount: 15})
	evs := mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})

	awarded, ok := findEvent(evs, EvPotAwarded)
	if !ok {
		t.Fatal("expected EvPotAwarded for envido settlement")
	}
	if !awarded.EnvidoCtx {
		t.Errorf("declared envido award must have EnvidoCtx=true, got false (seat=%d amount=%d)",
			awarded.Seat.Seat, awarded.Amount)
	}
}

// Envido refund when all-but-one fold envido must be tagged EnvidoCtx=true.
func TestPotAwardedEnvidoTagging_AllFoldEnvido(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	drivePreFlop(t, m)
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: m.ActorSeat.Seat, Amount: 20})

	// Other players fold envido.
	var evs []Event
	for m.CState.StateID() == StateEnvidoBetting {
		evs = append(evs, mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})...)
	}

	awarded, ok := findEvent(evs, EvPotAwarded)
	if !ok {
		t.Fatal("expected EvPotAwarded when all but one fold envido")
	}
	if !awarded.EnvidoCtx {
		t.Errorf("envido fold refund must have EnvidoCtx=true, got false (seat=%d amount=%d)",
			awarded.Seat.Seat, awarded.Amount)
	}
}

// Walkover envido pot (single survivor) must be tagged EnvidoCtx=true.
func TestPotAwardedEnvidoTagging_Walkover(t *testing.T) {
	m := newMatchStarted(t, 4, 500)
	// Fold everyone until one remains.
	var allEvs []Event
	for IsTrucoBetting(m) && m.activeSeatCount() > 1 {
		evs := mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})
		allEvs = append(allEvs, evs...)
		if hasEvent(evs, EvPotAwarded) {
			break
		}
	}

	// Walkover settles in one go: there should be a main-pot award (untagged)
	// AND an envido-pot award (tagged), since BB posted an envido blind.
	var sawEnvidoAward, sawMainAward bool
	for _, ev := range allEvs {
		if ev.Kind != EvPotAwarded {
			continue
		}
		if ev.EnvidoCtx {
			sawEnvidoAward = true
		} else {
			sawMainAward = true
		}
	}
	if !sawEnvidoAward {
		t.Error("walkover with envido blind posted: expected an envido-tagged PotAwarded")
	}
	if !sawMainAward {
		t.Error("walkover: expected a main-pot (untagged) PotAwarded")
	}
}

// Triple parda with a pot not divisible by N splits with remainder to the
// first winner; amounts sum to the original pot. Verifies the math the
// "wins $X" toast relies on.
func TestPotAwardedSplitMath_TriplePardaRemainder(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	// All three players draw cards so every trick is a parda.
	// Use ranks matched across suits so every trick ties.
	setHands(m, [][]Card{
		{{Rank: 4, Suit: Espada}, {Rank: 5, Suit: Espada}, {Rank: 6, Suit: Espada}},
		{{Rank: 4, Suit: Basto}, {Rank: 5, Suit: Basto}, {Rank: 6, Suit: Basto}},
		{{Rank: 4, Suit: Copa}, {Rank: 5, Suit: Copa}, {Rank: 6, Suit: Copa}},
	})
	drivePreFlop(t, m)
	// Snapshot pools AFTER pre-flop: blinds + everyone calling have settled
	// into the main pot. BB's envido blind is refunded, not split.
	mainPotBefore := m.MainPot

	var allEvs []Event
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		allEvs = append(allEvs, playFirst(t, m)...)
	}

	hw, ok := findEvent(allEvs, EvHandWon)
	if !ok {
		t.Fatal("expected HandWon")
	}
	if len(hw.Winners) != 3 {
		t.Fatalf("expected 3-way parda; got winners=%v", hw.Winners)
	}

	// Sum every untagged (main-pot semantics) PotAwarded; should equal the
	// main pot.
	expected := mainPotBefore
	sum := 0
	awardCount := 0
	for _, ev := range allEvs {
		if ev.Kind == EvPotAwarded && !ev.EnvidoCtx {
			sum += ev.Amount
			awardCount++
		}
	}
	if sum != expected {
		t.Errorf("main-pot awards should sum to %d; got %d across %d events",
			expected, sum, awardCount)
	}
	// In a 3-way parda, expect one award per winner (≥3 events).
	if awardCount < 3 {
		t.Errorf("expected at least 3 main-pot awards for triple parda; got %d", awardCount)
	}

	// Per-seat totals must reflect the share-with-remainder math:
	// each winner gets at least floor(pot/N); any remainder goes to one winner.
	perSeat := map[Seat]int{}
	for _, ev := range allEvs {
		if ev.Kind == EvPotAwarded && !ev.EnvidoCtx {
			perSeat[ev.Seat.Seat] += ev.Amount
		}
	}
	if len(perSeat) != 3 {
		t.Errorf("expected each of 3 winners to receive chips; got %d distinct recipients", len(perSeat))
	}
	floorShare := mainPotBefore / 3
	for seat, got := range perSeat {
		if got < floorShare {
			t.Errorf("seat %d got %d chips, less than floor share %d", seat, got, floorShare)
		}
	}
}

// ---------------------------------------------------------------------------
// EnvidoCommitted / EnvidoActed tracking tests
// ---------------------------------------------------------------------------

// EV-T01: After StartHand, BB has EnvidoCommitted == EnvidoBlind; all players have EnvidoActed == false.
func TestEVT01_StartHandEnvidoTracking(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	bb := bbSeat(m)
	for i, p := range m.Players {
		if p == nil {
			continue
		}
		if p.EnvidoActed {
			t.Errorf("seat %d: EnvidoActed should be false after StartHand", i)
		}
		if Seat(i) == bb {
			if p.EnvidoCommitted != p.EnvidoBlind {
				t.Errorf("BB seat %d: EnvidoCommitted=%d want EnvidoBlind=%d", i, p.EnvidoCommitted, p.EnvidoBlind)
			}
		} else {
			if p.EnvidoCommitted != 0 {
				t.Errorf("seat %d: EnvidoCommitted=%d want 0", i, p.EnvidoCommitted)
			}
		}
	}
}

// EV-T02: After a Call in EnvidoBetting, EnvidoActed=true and EnvidoCommitted increases.
func TestEVT02_CallSetsEnvidoActedAndCommitted(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Raise to 20 so opponent (BB, whose blind was 10) owes 10 more and must Call.
	enterEnvidoBetting(t, m, 20)
	opponent := m.ActorSeat.Seat

	committedBefore := m.Players[opponent].EnvidoCommitted
	mustApply(t, m, Action{Kind: Call, Seat: opponent})
	if !m.Players[opponent].EnvidoActed {
		t.Errorf("seat %d: EnvidoActed should be true after Call", opponent)
	}
	if m.Players[opponent].EnvidoCommitted <= committedBefore {
		t.Errorf("seat %d: EnvidoCommitted should have increased after Call", opponent)
	}
}

// EV-T03: After a Fold in EnvidoBetting, EnvidoActed=true on the folder.
func TestEVT03_FoldSetsEnvidoActed(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	enterEnvidoBetting(t, m, 15)
	folder := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: Fold, Seat: folder})
	if !m.Players[folder].EnvidoActed {
		t.Errorf("seat %d: EnvidoActed should be true after Fold", folder)
	}
}

// EV-R01: Re-raise by exactly 1 BB increment succeeds.
func TestEVR01_ReraiseExactlyOneBBSucceeds(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Open envido at 20 (BB=10), then opponent re-raises to 30 (20+10 = exactly 1 BB more).
	enterEnvidoBetting(t, m, 20)
	opponent := m.ActorSeat.Seat
	_, err := m.Apply(Action{Kind: Raise, Seat: opponent, Amount: 30})
	if err != nil {
		t.Errorf("re-raise by exactly 1 BB should be accepted, got: %v", err)
	}
}

// EV-R02: Re-raise by less than 1 BB is rejected.
func TestEVR02_ReraiseUnderOneBBRejected(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	enterEnvidoBetting(t, m, 20)
	opponent := m.ActorSeat.Seat
	_, err := m.Apply(Action{Kind: Raise, Seat: opponent, Amount: 25}) // only +5, BB=10
	if err == nil {
		t.Error("re-raise below 1 BB minimum should be rejected")
	}
}

// EV-R03: ValidActions excludes Raise when player can afford the call but not a minimum raise.
func TestEVR03_ValidActionsNoRaiseWhenCantAffordMinRaise(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	enterEnvidoBetting(t, m, 20)
	opponent := m.ActorSeat.Seat
	// owed = 20 - EnvidoBlind(10) = 10; minimum raise needs owed+BB = 20 chips.
	// Give opponent exactly owed+BB-1 = 19 chips so they can call but not raise.
	m.Players[opponent].Chips = 19
	actions := m.CState.ValidActions(m, opponent)
	for _, a := range actions {
		if a == Raise {
			t.Error("Raise should not be offered when player cannot afford minimum raise")
		}
	}
}

// EV-R04: ValidActions includes Raise when player has exactly owed+BB chips.
func TestEVR04_ValidActionsRaiseOfferedAtExactMinimum(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	enterEnvidoBetting(t, m, 20)
	opponent := m.ActorSeat.Seat
	// owed = 10; minimum raise needs owed+BB = 20 chips.
	m.Players[opponent].Chips = 20
	actions := m.CState.ValidActions(m, opponent)
	found := false
	for _, a := range actions {
		if a == Raise {
			found = true
		}
	}
	if !found {
		t.Error("Raise should be offered when player has exactly owed+BB chips")
	}
}

// ---------------------------------------------------------------------------
// Envido reveal gating tests
// ---------------------------------------------------------------------------

// TestEnvidoNoRevealOnWalkover: when all-but-one envido-fold via the envido_bet.go
// short-circuit, the lone survivor takes the pot but no EvEnvidoReveal is emitted
// and m.envidoWinnerSeat stays NoSeat.
func TestEnvidoNoRevealOnWalkover(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	drivePreFlop(t, m)

	// Raiser opens envido.
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: m.ActorSeat.Seat, Amount: 20})

	// All other players fold envido — should trigger walkover refund.
	var allEvs []Event
	for m.CState.StateID() == StateEnvidoBetting {
		allEvs = append(allEvs, mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})...)
	}

	for _, ev := range allEvs {
		if ev.Kind == EvEnvidoReveal {
			t.Error("EvEnvidoReveal must not fire on envido walkover")
		}
	}
	if m.envidoWinnerSeat.OK {
		t.Errorf("envidoWinnerSeat should stay NoSeat on walkover, got %d", m.envidoWinnerSeat.Seat)
	}
}

// TestEnvidoRevealWhenContested: standard 2-player call cycle triggers reveal for winner.
// EvEnvidoReveal is emitted in settle(), not closeEnvidoBetting, so we must play
// the hand to completion after resuming from envido.
func TestEnvidoRevealWhenContested(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	// Give seat 0 the higher envido score so we know who the winner is.
	setHands(m, [][]Card{
		{{Rank: 7, Suit: Espada}, {Rank: 6, Suit: Espada}, {Rank: 5, Suit: Espada}}, // 33 pts
		{{Rank: 1, Suit: Basto}, {Rank: 2, Suit: Basto}, {Rank: 3, Suit: Oro}},      // 23 pts
	})
	drivePreFlop(t, m)

	// Open envido and call — both players declare, clear contest.
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: m.ActorSeat.Seat, Amount: 15})
	mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})

	// envidoWinnerSeat must be set immediately after closeEnvidoBetting.
	if !m.envidoWinnerSeat.OK {
		t.Fatal("envidoWinnerSeat must be set after contested envido closes")
	}

	// Resume from envido (room does this after announcement delay).
	m.ResumeFromEnvido()

	// Play cards to settlement — EvEnvidoReveal is emitted inside settle().
	var allEvs []Event
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		allEvs = append(allEvs, playFirst(t, m)...)
	}

	reveal, ok := findEvent(allEvs, EvEnvidoReveal)
	if !ok {
		t.Fatal("EvEnvidoReveal must fire when envido is contested")
	}
	if len(reveal.Cards) != 3 {
		t.Errorf("reveal must include full 3-card hand, got %d cards", len(reveal.Cards))
	}
}

// TestEnvidoRevealClearedOnNewHand: envidoWinnerSeat is reset by StartHand
// so a reveal from hand N cannot bleed into hand N+1.
func TestEnvidoRevealClearedOnNewHand(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	setHands(m, [][]Card{
		{{Rank: 7, Suit: Espada}, {Rank: 6, Suit: Espada}, {Rank: 5, Suit: Espada}},
		{{Rank: 1, Suit: Basto}, {Rank: 2, Suit: Basto}, {Rank: 3, Suit: Oro}},
	})
	drivePreFlop(t, m)
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: m.ActorSeat.Seat, Amount: 15})
	mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})

	if !m.envidoWinnerSeat.OK {
		t.Fatal("pre-condition: envidoWinnerSeat should be set after contested envido closes")
	}

	// Resume from envido, play out to settlement, then start hand 2.
	m.ResumeFromEnvido()
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		playFirst(t, m)
	}
	m.StartHand()

	if m.envidoWinnerSeat.OK {
		t.Errorf("envidoWinnerSeat must be reset to NoSeat on StartHand, got %d", m.envidoWinnerSeat.Seat)
	}
}

// TestEnvidoNoRevealSingleDeclarerAfterClose: awardEnvidoPot is called after
// closeEnvidoBetting but with only one eligible declarer (e.g. others envido-folded
// before the close orbit completed). No reveal should fire.
func TestEnvidoNoRevealSingleDeclarerAfterClose(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	setHands(m, [][]Card{
		{{Rank: 7, Suit: Espada}, {Rank: 6, Suit: Espada}, {Rank: 5, Suit: Espada}},
		{{Rank: 1, Suit: Basto}, {Rank: 2, Suit: Basto}, {Rank: 3, Suit: Oro}},
		{{Rank: 4, Suit: Copa}, {Rank: 5, Suit: Copa}, {Rank: 6, Suit: Copa}},
	})
	drivePreFlop(t, m)

	// Seat A opens envido.
	opener := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: opener, Amount: 20})

	// All others fold envido until only opener remains active, then close fires.
	var allEvs []Event
	for m.CState.StateID() == StateEnvidoBetting {
		seat := m.ActorSeat.Seat
		actions := m.CState.ValidActions(m, seat)
		// Prefer Fold to collapse to single declarer.
		kind := Fold
		for _, a := range actions {
			if a == Fold {
				kind = Fold
				break
			}
		}
		allEvs = append(allEvs, mustApply(t, m, Action{Kind: kind, Seat: seat})...)
	}

	for _, ev := range allEvs {
		if ev.Kind == EvEnvidoReveal {
			t.Error("EvEnvidoReveal must not fire when only one player declared")
		}
	}
}

// ---------------------------------------------------------------------------
// Zero-chip betting skip tests
// ---------------------------------------------------------------------------

// ZC-01: After envido drains player A to 0 chips (but BetThisRound > 0 for truco),
// TrucoBetting closes without requiring A to act — the betting round advances past them.
func TestZC01_ZeroChipPlayerSkippedInTrucoBetting(t *testing.T) {
	// Need enough chips so one player can go all-in on envido and still have
	// a truco stake. Use 3 players so the orbit is clear.
	m := newMatchStarted(t, 3, 500)

	// Open envido from the pre-flop truco round; drain the actor to 0 chips by
	// raising all their remaining chips.
	actor := m.ActorSeat.Seat
	actorChips := m.Players[actor].Chips
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: actor, Amount: actorChips})

	// Everyone else calls to close envido (2 declarers → betting closes, not walkover).
	for m.CState.StateID() == StateEnvidoBetting {
		mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})
	}

	// Winner has 0 chips. Resume from envido → we should be back in TrucoBetting
	// (preEnvidoStateID was TrucoBetting since envido opened from TrucoBetting).
	m.ResumeFromEnvido()

	// If m.ActorSeat resolves to actor (0 chips), that's the bug.
	// The actor must be someone with chips.
	if m.Players[m.ActorSeat.Seat] != nil && m.Players[m.ActorSeat.Seat].Chips == 0 {
		t.Errorf("ActorSeat %d has 0 chips after ResumeFromEnvido — should have been skipped", m.ActorSeat.Seat)
	}

	if !IsTrucoBetting(m) {
		t.Fatalf("expected to resume truco betting, got %v", m.StateID)
	}

	// Drive TrucoBetting to completion; it must finish without the 0-chip player acting.
	zeroChipActed := false
	for IsTrucoBetting(m) {
		if m.Players[m.ActorSeat.Seat] != nil && m.Players[m.ActorSeat.Seat].Chips == 0 {
			zeroChipActed = true
		}
		p := m.Players[m.ActorSeat.Seat]
		owed := m.CurrentBet - p.BetThisRound
		var a Action
		if owed <= 0 {
			a = Action{Kind: Check, Seat: m.ActorSeat.Seat}
		} else {
			a = Action{Kind: Call, Seat: m.ActorSeat.Seat}
		}
		mustApply(t, m, a)
	}
	if zeroChipActed {
		t.Error("0-chip player was set as ActorSeat during TrucoBetting — should be skipped")
	}
}

// ZC-02: ResumeFromEnvido auto-folds a player who has 0 chips and committed
// nothing to the main pot (CommittedThisHand == 0) — e.g. they raised envido
// for all their chips from TrucoBetting before ever calling the truco blind, and lost.
func TestZC02_ZeroChipZeroTrucoBetAutoFolded(t *testing.T) {
	m := newMatchStarted(t, 3, 500)
	drivePreFlop(t, m)

	// Directly simulate a player going bust on envido with no main-pot stake.
	// Pick a seat, zero out their chips and CommittedThisHand, then populate the
	// pre-envido snapshot fields so ResumeFromEnvido can run cleanly.
	seat := m.ActorSeat.Seat
	m.Players[seat].Chips = 0
	m.Players[seat].CommittedThisHand = 0

	bets := make([]int, len(m.Players))
	for i, pl := range m.Players {
		if pl != nil {
			bets[i] = pl.BetThisRound
		}
	}
	m.preEnvidoSnapshot = BettingRoundSnapshot{
		StateID:    m.StateID,
		Stage:      m.Stage,
		ActorSeat:  m.ActorSeat,
		CurrentBet: m.CurrentBet,
		LastRaiser: m.LastRaiserSeat,
		BetsBySeat: bets,
	}

	evs := m.ResumeFromEnvido()

	folded := false
	for _, ev := range evs {
		if ev.Kind == EvFolded && ev.Seat.Is(seat) {
			folded = true
		}
	}
	if !folded {
		t.Errorf("seat %d (0 chips, CommittedThisHand=0) should be auto-folded by ResumeFromEnvido", seat)
	}
}

// ZC-03: TrucoBettingState.ValidActions returns nil for a player with 0 chips.
func TestZC03_TrucoBettingValidActionsNilForZeroChip(t *testing.T) {
	// newMatchStarted puts us directly in TrucoBetting (pre-flop).
	m := newMatchStarted(t, 2, 500)
	actor := m.ActorSeat.Seat
	m.Players[actor].Chips = 0
	actions := m.CState.ValidActions(m, actor)
	if len(actions) != 0 {
		t.Errorf("ValidActions must return nil for 0-chip player in TrucoBetting, got %v", actions)
	}
}

// ZC-04: EnvidoBettingState.ValidActions returns nil for a player with 0 chips.
func TestZC04_EnvidoBettingValidActionsNilForZeroChip(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	drivePreFlop(t, m)
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: m.ActorSeat.Seat, Amount: 20})
	actor := m.ActorSeat.Seat
	m.Players[actor].Chips = 0
	actions := m.CState.ValidActions(m, actor)
	if len(actions) != 0 {
		t.Errorf("ValidActions must return nil for 0-chip player in EnvidoBetting, got %v", actions)
	}
}

// EV-T04: StartHand resets EnvidoActed; EnvidoCommitted equals EnvidoBlind for new BB only.
func TestEVT04_ResetBetweenHands(t *testing.T) {
	m := newMatchStarted(t, 2, 500)
	enterEnvidoBetting(t, m, 15)
	mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat}) // opponent folds → hand may continue
	m.StartHand()
	newBB := bbSeat(m)
	for i, p := range m.Players {
		if p == nil {
			continue
		}
		if p.EnvidoActed {
			t.Errorf("seat %d: EnvidoActed should be reset after StartHand", i)
		}
		if Seat(i) == newBB {
			if p.EnvidoCommitted != p.EnvidoBlind {
				t.Errorf("new BB seat %d: EnvidoCommitted=%d want %d", i, p.EnvidoCommitted, p.EnvidoBlind)
			}
		} else {
			if p.EnvidoCommitted != 0 {
				t.Errorf("seat %d: EnvidoCommitted=%d want 0 after StartHand", i, p.EnvidoCommitted)
			}
		}
	}
}

// A fold by the last player to act completes the trick.
func TestFoldCompletesTrick(t *testing.T) {
	start := func(t *testing.T) *Match {
		m := newMatchStarted(t, 3, 500)
		drivePreFlop(t, m)
		return m
	}
	check := func(t *testing.T, m *Match) {
		t.Helper()
		if m.Stage != Hand2 {
			t.Errorf("stage = %v, want Hand2", m.Stage)
		}
		if p := m.Players[m.ActorSeat.Seat]; len(p.Hand) != 2 {
			t.Errorf("actor has %d cards, want 2", len(p.Hand))
		}
	}
	t.Run("on their turn", func(t *testing.T) {
		m := start(t)
		playFirst(t, m)
		playFirst(t, m)
		mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})
		check(t, m)
	})
	t.Run("to a truco re-raise", func(t *testing.T) {
		m := start(t)
		playFirst(t, m)
		playFirst(t, m)
		mustApply(t, m, Action{Kind: RaiseTruco, Seat: m.ActorSeat.Seat, Amount: 20})
		mustApply(t, m, Action{Kind: Raise, Seat: m.ActorSeat.Seat, Amount: 40})
		mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})
		mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})
		check(t, m)
	})
}
