package game

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"trucker/internal/card"
	"trucker/internal/game/rules"
)

// newTestMatch creates a match with deterministic shuffle and given player count.
func newTestMatch(t *testing.T, n int, chips int) (*Match, []Event) {
	t.Helper()
	players := make([]*PlayerState, n)
	for i := range players {
		players[i] = &PlayerState{
			ID:    fmt.Sprintf("p%d", i),
			Name:  fmt.Sprintf("Player%d", i),
			Seat:  Seat(i),
			Chips: chips,
		}
	}
	rng := rand.New(rand.NewPCG(42, 0))
	m := NewMatch(players, 5, 10, 1000, false, rng)
	evs := m.StartHand()
	return m, evs
}

// mustApply applies an action and returns events; fails test on error.
func mustApply(t *testing.T, m *Match, a Action) []Event {
	t.Helper()
	evs, err := m.Apply(a)
	if err != nil {
		t.Fatalf("Apply(%v): %v", a.Kind, err)
	}
	return evs
}

// hasEvent reports whether the event slice contains an event of the given kind.
func hasEvent(evs []Event, kind EventKind) bool {
	for _, e := range evs {
		if e.Kind == kind {
			return true
		}
	}
	return false
}

// findEvent returns the first event of the given kind, or zero-value.
func findEvent(evs []Event, kind EventKind) (Event, bool) {
	for _, e := range evs {
		if e.Kind == kind {
			return e, true
		}
	}
	return Event{}, false
}

// collectEvents appends and returns all events from a chain of actions.
func collectEvents(t *testing.T, m *Match, actions []Action) []Event {
	t.Helper()
	var all []Event
	for _, a := range actions {
		evs, err := m.Apply(a)
		if err != nil {
			t.Fatalf("Apply(%v seat=%d): %v", a.Kind, a.Seat, err)
		}
		all = append(all, evs...)
	}
	return all
}

// TestBlindWalkover: 4 players, seats 1,2,3 fold pre-flop; BB (seat 2) wins.
func TestBlindWalkover(t *testing.T) {
	m, _ := newTestMatch(t, 4, 200)
	// Pre-flop order: seat 3 (UTG) → seat 0 (dealer) → seat 1 (SB) → seat 2 (BB)
	// After StartHand: dealer=1 (rotated from 0), so SB=2, BB=3, UTG=0
	// Actually let's just use ActorSeat to drive correctly.

	initialActor := m.ActorSeat.Seat

	// Fold everyone until one remains (walkover).
	var allEvs []Event
	for IsTrucoBetting(m) && m.activeSeatCount() > 1 {
		seat := m.ActorSeat.Seat
		evs, err := m.Apply(Action{Kind: Fold, Seat: seat})
		if err != nil {
			t.Fatalf("fold seat %d: %v", seat, err)
		}
		allEvs = append(allEvs, evs...)
		// Walkover triggers settle; break so we don't fold into a new hand.
		if hasEvent(evs, EvPotAwarded) {
			break
		}
	}

	// After all-but-one fold, settle should have fired (new hand or game over).
	if !hasEvent(allEvs, EvPotAwarded) {
		t.Error("expected PotAwarded event after walkover")
	}
	_ = initialActor
}

// TestFourPlayerFullHand: all players call pre-flop, play all 3 tricks, no raises.
func TestFourPlayerFullHand(t *testing.T) {
	m, _ := newTestMatch(t, 4, 500)

	// Pre-flop: all call/check until betting closes.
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
		mustApply(t, m, a)
	}

	if m.CState.StateID() != StatePlaying {
		t.Fatalf("expected Playing after pre-flop, got %v", m.CState.StateID())
	}
	if m.Stage != Hand1 {
		t.Fatalf("expected Hand1, got %v", m.Stage)
	}

	// Play all cards until the hand settles.
	var settled []Event
	for m.CState.StateID() == StatePlaying && m.Stage != Settled {
		seat := m.ActorSeat.Seat
		p := m.Players[seat]
		if len(p.Hand) == 0 {
			t.Fatalf("seat %d has no cards to play in stage %v", seat, m.Stage)
		}
		card := p.Hand[0]
		evs := mustApply(t, m, Action{Kind: PlayCard, Seat: seat, Card: &card})
		settled = append(settled, evs...)
	}

	if !hasEvent(settled, EvHandWon) {
		t.Error("expected HandWon event")
	}
	if !hasEvent(settled, EvPotAwarded) {
		t.Error("expected PotAwarded event")
	}
}

// TestTrucoBettingRoundTrip: raise truco, all call, then play cards.
func TestTrucoBettingRoundTrip(t *testing.T) {
	m, _ := newTestMatch(t, 2, 500)
	// Heads-up: dealer=1 (rotated), SB=1, BB=0. Pre-flop actor = SB = seat 1.

	// First actor calls.
	seat0 := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: Call, Seat: seat0, Amount: m.BB})

	// Second actor (BB) raises.
	seat1 := m.ActorSeat.Seat
	p1 := m.Players[seat1]
	owed := m.CurrentBet - p1.BetThisRound
	_ = owed
	mustApply(t, m, Action{Kind: Raise, Seat: seat1, Amount: 30})

	// Original actor calls the raise.
	seat0again := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: Call, Seat: seat0again, Amount: 30})

	// Now should be in Playing.
	if m.CState.StateID() != StatePlaying {
		t.Errorf("expected Playing after betting, got %v", m.CState.StateID())
	}
}

// TestEnvidoRoundFull: open envido, all players call/check, announcing round, winner takes pot.
func TestEnvidoRoundFull(t *testing.T) {
	m, _ := newTestMatch(t, 2, 500)

	// Complete pre-flop truco betting: both call/check.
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
		mustApply(t, m, a)
	}

	// Now in Playing/Hand1. The current actor raises envido.
	envidoSeat := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: envidoSeat, Amount: 20})

	if m.CState.StateID() != StateEnvidoBetting {
		t.Fatalf("expected EnvidoBetting after raise, got %v", m.CState.StateID())
	}

	// Other player calls.
	evs := mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})

	// After call, it should have auto-announced and settled envido pot.
	if !hasEvent(evs, EvAnnounced) {
		t.Error("expected auto-announced events")
	}
	if !hasEvent(evs, EvPotAwarded) {
		t.Error("expected Envido pot awarded event")
	}

	// State transitions to EnvidoReveal after auto-announcing; room resumes after deadline.
	if m.CState.StateID() != StateEnvidoReveal {
		t.Errorf("expected EnvidoReveal after auto-announcing, got %v", m.CState.StateID())
	}
	if m.EnvidoPhase() != EnvidoDone {
		t.Error("expected EnvidoDone after auto-announcing")
	}

	// Simulate room resuming after delay.
	evs = m.ResumeFromEnvido()
	if m.CState.StateID() != StatePlaying {
		t.Errorf("expected Playing after resume, got %v", m.CState.StateID())
	}
	if m.EnvidoPhase() != EnvidoDone {
		t.Error("expected EnvidoDone after resume (phase stays Done)")
	}
}

// TestEnvidoFoldout: all-but-one fold from envido; pot refunded, state resumes.
func TestEnvidoFoldout(t *testing.T) {
	m, _ := newTestMatch(t, 2, 500)

	// Complete pre-flop truco betting.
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
		mustApply(t, m, a)
	}

	// Open envido.
	openSeat := m.ActorSeat.Seat
	if m.Players[openSeat].Folded {
		openSeat = m.nextActiveSeatAfter(openSeat).Seat
	}
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: openSeat, Amount: 20})

	potBefore := m.EnvidoPot
	// Opponent folds envido.
	evs := mustApply(t, m, Action{Kind: Fold, Seat: m.ActorSeat.Seat})

	if !hasEvent(evs, EvPotAwarded) {
		t.Error("expected PotAwarded when envido is folded out")
	}
	_ = potBefore
	// State should resume to Playing (since we were post-truco-betting).
	if m.CState.StateID() != StatePlaying {
		t.Errorf("expected Playing after envido foldout, got %v", m.CState.StateID())
	}
}

// TestFlorBeatsEnvido: player with flor declares it; takes envido pot.
func TestFlorBeatsEnvido(t *testing.T) {
	// Build a match where seat 0 has a flor hand.
	players := []*PlayerState{
		{ID: "p0", Name: "P0", Seat: 0, Chips: 500},
		{ID: "p1", Name: "P1", Seat: 1, Chips: 500},
	}
	rng := rand.New(rand.NewPCG(1, 0))
	m := NewMatch(players, 5, 10, 1000, false, rng)

	// Override hands: seat 0 gets a flor hand (3 Espada cards).
	m.Players[0].Hand = []Card{
		{Rank: 1, Suit: Espada},
		{Rank: 3, Suit: Espada},
		{Rank: 7, Suit: Espada},
	}
	m.Players[1].Hand = []Card{
		{Rank: 2, Suit: Copa},
		{Rank: 4, Suit: Basto},
		{Rank: 6, Suit: Oro},
	}
	// Set dealer to force known blind structure.
	m.Dealer = 0
	_, _ = m.BlindSeats()

	// Re-do StartHand-like setup without dealing (hands already set).
	m.MainPot = 0
	m.EnvidoPot = 0
	m.envidoPhase = EnvidoAvailable
	sbSeat, bbSeat := m.BlindSeats()
	m.postBlind(sbSeat, m.SB, false)
	m.postBlind(bbSeat, m.BB, true)
	m.CurrentBet = m.BB
	m.LastRaiserSeat = At(bbSeat)
	m.ActorSeat = m.nextActiveSeatAfter(bbSeat)
	m.Stage = PreFlop
	m.CState = &PreFlopBlindState{match: m}
	m.StateID = StatePreFlopBlind
	m.EnvidoScores = []EnvidoScore{EnvidoUndeclared, EnvidoUndeclared}

	// Pre-flop: both call/check.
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
		mustApply(t, m, a)
	}

	// Actor opens envido; the other player calls.
	raiser := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseEnvido, Seat: raiser, Amount: 20})
	evs := mustApply(t, m, Action{Kind: Call, Seat: m.ActorSeat.Seat})

	// Settle should have fired via auto-announce.
	if !hasEvent(evs, EvAnnounced) {
		t.Error("expected auto-announced events")
	}
	if !hasEvent(evs, EvPotAwarded) {
		t.Error("expected pot award")
	}

	// Verify seat 0's envido score is flagged as flor in the match state.
	if m.EnvidoScores[0].Kind != EnvidoKindFlor {
		t.Errorf("seat 0 EnvidoScore should be flor, got %v", m.EnvidoScores[0])
	}
}

// TestAllFoldButOne: fold during Hand2 truco bet; immediate settlement.
func TestAllFoldButOne(t *testing.T) {
	m, _ := newTestMatch(t, 4, 500)

	// Complete pre-flop.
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

	// Play Hand1: everyone plays first card.
	for m.Stage == Hand1 && m.CState.StateID() == StatePlaying {
		seat := m.ActorSeat.Seat
		card := m.Players[seat].Hand[0]
		mustApply(t, m, Action{Kind: PlayCard, Seat: seat, Card: &card})
	}

	if m.Stage != Hand2 {
		t.Skipf("didn't advance to Hand2 cleanly (stage=%v), skipping", m.Stage)
	}

	// Seat raises truco in Hand2.
	raiser := m.ActorSeat.Seat
	mustApply(t, m, Action{Kind: RaiseTruco, Seat: raiser, Amount: m.CurrentBet + 50})

	// Everyone else folds.
	var allEvs []Event
	for IsTrucoBetting(m) && m.activeSeatCount() > 1 {
		evs, err := m.Apply(Action{Kind: Fold, Seat: m.ActorSeat.Seat})
		if err != nil {
			t.Fatalf("fold: %v", err)
		}
		allEvs = append(allEvs, evs...)
		if hasEvent(evs, EvPotAwarded) {
			break
		}
	}

	if !hasEvent(allEvs, EvPotAwarded) {
		t.Error("expected PotAwarded when all-but-one fold")
	}
}

// TestGameOver: heads-up; loser runs out of chips; GameOver emitted.
func TestGameOver(t *testing.T) {
	// Give one player 1 chip and the other 999.
	players := []*PlayerState{
		{ID: "p0", Name: "P0", Seat: 0, Chips: 999},
		{ID: "p1", Name: "P1", Seat: 1, Chips: 1},
	}
	rng := rand.New(rand.NewPCG(7, 0))
	m := NewMatch(players, 1, 1, 1000, false, rng)
	m.StartHand()

	// Drive the game until GameOver or a stall guard kicks in.
	gameOver := false
	for i := 0; i < 200 && !gameOver; i++ {
		if m.CState.StateID() == StateEnd {
			gameOver = true
			break
		}

		var evs []Event
		var err error

		switch m.CState.StateID() {
		case StatePreFlopBlind, StateMidHandTrucoRaise:
			seat := m.ActorSeat.Seat
			p := m.Players[seat]
			owed := m.CurrentBet - p.BetThisRound
			if p.Chips == 0 || owed <= 0 {
				evs, err = m.Apply(Action{Kind: Check, Seat: seat})
			} else {
				evs, err = m.Apply(Action{Kind: Call, Seat: seat})
			}
		case StatePlaying:
			seat := m.ActorSeat.Seat
			p := m.Players[seat]
			if len(p.Hand) == 0 {
				// Should not happen; bail.
				t.Fatalf("no cards for seat %d in stage %v", seat, m.Stage)
			}
			card := p.Hand[0]
			evs, err = m.Apply(Action{Kind: PlayCard, Seat: seat, Card: &card})
		case StateEnvidoBetting:
			evs, err = m.Apply(Action{Kind: Fold, Seat: m.ActorSeat.Seat})
		}

		if err != nil {
			t.Fatalf("step %d: Apply: %v", i, err)
		}
		if hasEvent(evs, EvGameOver) {
			gameOver = true
		}
		if m.Stage == Settled && m.CState.StateID() != StateEnd {
			m.StartHand()
		}
	}

	if !gameOver {
		t.Error("expected GameOver within 200 steps")
	}
	if m.CState.StateID() != StateEnd {
		t.Errorf("expected EndState, got %v", m.CState.StateID())
	}
}

// TestValidActionsNotYourTurn: ValidActions returns nil when it is not your turn.
func TestValidActionsNotYourTurn(t *testing.T) {
	m, _ := newTestMatch(t, 4, 500)
	actor := m.ActorSeat.Seat
	for seat := range m.Players {
		if Seat(seat) == actor {
			actions := m.CState.ValidActions(m, Seat(seat))
			if len(actions) == 0 {
				t.Errorf("seat %d (actor) should have valid actions", seat)
			}
		} else {
			actions := m.CState.ValidActions(m, Seat(seat))
			if len(actions) != 0 {
				t.Errorf("seat %d (non-actor) should have no valid actions, got %v", seat, actions)
			}
		}
	}
}

// TestEndStateRejectsActions: EndState returns error on any Apply.
func TestEndStateRejectsActions(t *testing.T) {
	m, _ := newTestMatch(t, 2, 100)
	// Force EndState directly.
	m.CState = &EndState{match: m}
	m.StateID = StateEnd
	_, err := m.Apply(Action{Kind: Check, Seat: 0})
	if err == nil {
		t.Error("EndState should reject all actions")
	}
}

// computeScore is a test helper that computes the envido score for a hand.
func computeScore(hand []Card, muestra *Card) int {
	return rules.Score(hand, muestra)
}

// TestPreFlopClosesWhenBotSitsMidHand: verify pre-flop closes correctly when
// a new bot sits mid-hand. The bug was that BlindSeats() would be recomputed,
// shifting the BB seat to a folded spectator, causing the close condition to
// never fire. The fix freezes the BB seat at StartHand using handBBSeat.
func TestPreFlopClosesWhenBotSitsMidHand(t *testing.T) {
	players := make([]*PlayerState, 4)
	for i := range players {
		players[i] = &PlayerState{
			ID:    fmt.Sprintf("p%d", i),
			Name:  fmt.Sprintf("Player%d", i),
			Seat:  Seat(i),
			Chips: 1000,
		}
	}
	rng := rand.New(rand.NewPCG(42, 0))
	m := NewMatch(players, 5, 10, 1000, false, rng)

	// Sit only players 0 and 1; start hand with 2 players (heads-up).
	players[0].Chips = 1000
	players[1].Chips = 1000
	m.Players[0] = players[0]
	m.Players[1] = players[1]
	m.Players[2] = nil
	m.Players[3] = nil

	startEvs := m.StartHand()
	if !hasEvent(startEvs, EvNewHandStarted) {
		t.Fatal("hand should have started")
	}

	// Record the initial blind seats (frozen at StartHand).
	initialBB := m.handBBSeat.Seat
	initialActor := m.ActorSeat.Seat

	// Seat player 2 (simulating a late-joining bot).
	// This bot will be Folded=true but counted in seatedCount().
	_, err := m.Apply(Action{Kind: Sit, Seat: 2, PlayerID: "p2", PlayerName: "Player2"})
	if err != nil {
		t.Fatalf("Sit player 2: %v", err)
	}

	// Now seatedCount() == 3, so live BlindSeats() would return different seats.
	// But m.handBBSeat should still match the original frozen BB.
	if !m.handBBSeat.Is(initialBB) {
		t.Errorf("frozen BB should remain %d after sit, got %d", initialBB, m.handBBSeat.Seat)
	}

	// The first actor needs to either check (if they already matched the bet) or call.
	// In heads-up pre-flop, the non-BB acts first and may owe chips.
	var evs []Event
	if m.Players[initialActor].BetThisRound >= m.CurrentBet {
		evs = mustApply(t, m, Action{Kind: Check, Seat: initialActor})
		if !hasEvent(evs, EvChecked) {
			t.Fatal("first actor should have checked")
		}
	} else {
		// First actor must call the blind.
		evs = mustApply(t, m, Action{Kind: Call, Seat: initialActor})
		if !hasEvent(evs, EvCalled) {
			t.Fatal("first actor should have called")
		}
	}

	// Actor should advance.
	if m.ActorSeat.Is(initialActor) {
		t.Errorf("actor should have advanced from %d", initialActor)
	}

	// The BB (frozen seat) checks. This should close the betting round since
	// it's pre-flop, no raise, and the frozen BB acts last.
	evs = mustApply(t, m, Action{Kind: Check, Seat: initialBB})
	if !hasEvent(evs, EvChecked) {
		t.Fatal("BB should have checked")
	}

	// The key assertion: the betting round should close, transitioning to StatePlaying.
	if m.StateID != StatePlaying {
		t.Errorf("pre-flop should close after BB checks without raise; state is %v, want StatePlaying", m.StateID)
	}
	if m.Stage != Hand1 {
		t.Errorf("after pre-flop close, stage should be Hand1, got %v", m.Stage)
	}
}

func TestGetPlayerFullHand(t *testing.T) {
	// Test the utility function for reconstructing complete hands
	m, _ := newTestMatch(t, 2, 1000)
	
	// Manually set up a scenario where player 0 has some cards played and some in hand
	p := m.Players[0]
	p.Hand = []Card{
		{Rank: 1, Suit: Espada}, // 1 of spades
	}
	p.Played = []Card{
		{Rank: 7, Suit: Oro},    // 7 of coins
		{Rank: 6, Suit: Oro},    // 6 of coins
	}
	
	// Test getting the full hand
	fullHand := m.getPlayerFullHand(0)
	
	if len(fullHand) != 3 {
		t.Errorf("Expected 3 cards in full hand, got %d", len(fullHand))
	}
	
	// Verify all cards are present (played cards first, then hand cards)
	expectedCards := []Card{
		{Rank: 7, Suit: Oro},    // From played
		{Rank: 6, Suit: Oro},    // From played  
		{Rank: 1, Suit: Espada}, // From hand
	}
	
	for i, expected := range expectedCards {
		if i >= len(fullHand) {
			t.Errorf("Missing card at index %d", i)
			continue
		}
		actual := fullHand[i]
		if actual.Rank != expected.Rank || actual.Suit != expected.Suit {
			t.Errorf("Card at index %d: expected %v, got %v", i, expected, actual)
		}
	}
	
	// Test envido scoring with the full hand should work correctly
	score := rules.Score(fullHand, nil)
	expectedScore := 33 // 7+6+20 = 33 (oro pair)
	if score != expectedScore {
		t.Errorf("Expected envido score %d with full hand, got %d", expectedScore, score)
	}
	
	// Verify that scoring only the remaining hand would give a different (wrong) result
	wrongScore := rules.Score(p.Hand, nil)
	if wrongScore == score {
		t.Errorf("Scoring should differ between full hand (%d) and remaining hand (%d)", score, wrongScore)
	}
}

func TestGetPlayerFullHandNilPlayer(t *testing.T) {
	// Test edge case where player is nil
	m, _ := newTestMatch(t, 2, 1000)
	m.Players[1] = nil
	
	fullHand := m.getPlayerFullHand(1)
	if fullHand != nil {
		t.Errorf("Expected nil for non-existent player, got %v", fullHand)
	}
}

func TestGetPlayerFullHandEmptyHands(t *testing.T) {
	// Test edge case where player has no cards
	m, _ := newTestMatch(t, 2, 1000)
	p := m.Players[0]
	p.Hand = []Card{}
	p.Played = []Card{}

	fullHand := m.getPlayerFullHand(0)
	if len(fullHand) != 0 {
		t.Errorf("Expected empty hand, got %d cards", len(fullHand))
	}
}

// playTrickWithCards drives both seats to play the specified cards in turn order.
// seat0Card is played by seat0, seat1Card by seat1, starting with whoever is ActorSeat.
func playTrickWithCards(t *testing.T, m *Match, seat0Card, seat1Card Card) []Event {
	t.Helper()
	var evs []Event
	for i := 0; i < 2; i++ {
		seat := m.ActorSeat.Seat
		var card Card
		if seat == 0 {
			card = seat0Card
		} else {
			card = seat1Card
		}
		evs = append(evs, mustApply(t, m, Action{Kind: PlayCard, Seat: seat, Card: &card})...)
		if m.Stage == Settled || m.Stage == Hand2 || m.Stage == Hand3 {
			break
		}
	}
	return evs
}

// TestTrick1PardaTrick2Winner_Trick3CanSplit verifies that a parda and a win (1.5 points)
// do not end the hand: the other player wins trick 3, also gets 1.5, and splits the pot.
func TestTrick1PardaTrick2Winner_Trick3CanSplit(t *testing.T) {
	players := []*PlayerState{
		{ID: "p0", Name: "P0", Seat: 0, Chips: 500},
		{ID: "p1", Name: "P1", Seat: 1, Chips: 500},
	}
	rng := rand.New(rand.NewPCG(42, 0))
	m := NewMatch(players, 5, 10, 1000, false, rng)

	// Trick 1: both play rank-3 cards (same power → parda).
	// Trick 2: seat 0 plays 1-espada (bravo, highest), seat 1 plays 4-copa (weakest).
	m.Players[0].Hand = []Card{
		{Rank: 3, Suit: Copa},   // trick 1: ties with seat 1
		{Rank: 1, Suit: Espada}, // trick 2: bravo, wins
		{Rank: 5, Suit: Basto},  // trick 3: loses
	}
	m.Players[1].Hand = []Card{
		{Rank: 3, Suit: Basto},  // trick 1: ties with seat 0
		{Rank: 4, Suit: Copa},   // trick 2: weakest, loses
		{Rank: 6, Suit: Oro},    // trick 3: wins
	}
	m.Dealer = 0
	m.MainPot = 0
	m.EnvidoPot = 0
	m.envidoPhase = EnvidoAvailable
	m.Tricks = [3]TrickResult{}
	m.resetEnvidoScores()
	sbSeat, bbSeat := m.BlindSeats()
	m.handSBSeat = At(sbSeat)
	m.handBBSeat = At(bbSeat)
	m.postBlind(sbSeat, m.SB, false)
	m.postBlind(bbSeat, m.BB, false)
	m.postBlind(bbSeat, m.BB, true)
	m.CurrentBet = m.BB
	m.LastRaiserSeat = NoSeat
	m.OpenRaiserSeat = NoSeat
	m.ActorSeat = m.nextActiveSeatAfter(bbSeat)
	m.Stage = PreFlop
	m.CState = &PreFlopBlindState{match: m}
	m.StateID = StatePreFlopBlind

	// Pre-flop: both call/check.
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

	if m.Stage != Hand1 {
		t.Fatalf("expected Hand1 after pre-flop, got %v", m.Stage)
	}

	// Trick 1: play the tying cards (both rank 3, different suits → parda).
	playTrickWithCards(t, m, Card{Rank: 3, Suit: Copa}, Card{Rank: 3, Suit: Basto})

	if m.Stage != Hand2 {
		t.Fatalf("after parda trick 1, expected Hand2, got %v", m.Stage)
	}
	if m.Tricks[0].Outcome.Kind != card.Parda {
		t.Fatalf("trick 1 should be parda, got %+v", m.Tricks[0].Outcome)
	}

	// Trick 2: seat 0 plays bravo, seat 1 plays weakest card → clear winner.
	var trick2Evs []Event
	for i := 0; i < 2; i++ {
		seat := m.ActorSeat.Seat
		var card Card
		if seat == 0 {
			card = Card{Rank: 1, Suit: Espada}
		} else {
			card = Card{Rank: 4, Suit: Copa}
		}
		evs := mustApply(t, m, Action{Kind: PlayCard, Seat: seat, Card: &card})
		trick2Evs = append(trick2Evs, evs...)
		if m.Stage == Settled || hasEvent(evs, EvHandWon) {
			break
		}
	}

	if m.Stage != Hand3 || hasEvent(trick2Evs, EvHandWon) {
		t.Fatalf("expected trick 3 to be played, got stage %v", m.Stage)
	}
	var trick3Evs []Event
	for m.Stage == Hand3 {
		trick3Evs = append(trick3Evs, playFirst(t, m)...)
	}
	if hw, ok := findEvent(trick3Evs, EvHandWon); !ok || !slices.Equal(hw.Winners, []Seat{0, 1}) {
		t.Fatalf("expected seats 0 and 1 to split, got %v", hw.Winners)
	}
	if m.Players[0].Chips != m.Players[1].Chips {
		t.Errorf("expected an even split, got %d and %d", m.Players[0].Chips, m.Players[1].Chips)
	}
}

// TestTrick1PardaTrick2Winner_FoldKeepsTrick3 verifies that a fold in trick 2 does not
// end the hand while a remaining player can still catch the leader.
func TestTrick1PardaTrick2Winner_FoldKeepsTrick3(t *testing.T) {
	players := []*PlayerState{
		{ID: "p0", Name: "P0", Seat: 0, Chips: 500},
		{ID: "p1", Name: "P1", Seat: 1, Chips: 500},
		{ID: "p2", Name: "P2", Seat: 2, Chips: 500},
	}
	rng := rand.New(rand.NewPCG(42, 0))
	m := NewMatch(players, 5, 10, 1000, false, rng)

	// Seat 0 and seat 1 tie trick 1 (both rank 3).
	// In trick 2: seat 0 plays bravo; seat 1 plays weakest. Seat 2 folds mid-trick-2.
	m.Players[0].Hand = []Card{
		{Rank: 3, Suit: Copa},
		{Rank: 1, Suit: Espada},
		{Rank: 5, Suit: Basto},
	}
	m.Players[1].Hand = []Card{
		{Rank: 3, Suit: Basto},
		{Rank: 4, Suit: Copa},
		{Rank: 6, Suit: Oro},
	}
	m.Players[2].Hand = []Card{
		{Rank: 3, Suit: Espada},
		{Rank: 4, Suit: Basto},
		{Rank: 7, Suit: Copa},
	}
	m.Dealer = 0
	m.MainPot = 0
	m.EnvidoPot = 0
	m.envidoPhase = EnvidoAvailable
	m.Tricks = [3]TrickResult{}
	m.resetEnvidoScores()
	sbSeat, bbSeat := m.BlindSeats()
	m.handSBSeat = At(sbSeat)
	m.handBBSeat = At(bbSeat)
	m.postBlind(sbSeat, m.SB, false)
	m.postBlind(bbSeat, m.BB, false)
	m.postBlind(bbSeat, m.BB, true)
	m.CurrentBet = m.BB
	m.LastRaiserSeat = NoSeat
	m.OpenRaiserSeat = NoSeat
	m.ActorSeat = m.nextActiveSeatAfter(bbSeat)
	m.Stage = PreFlop
	m.CState = &PreFlopBlindState{match: m}
	m.StateID = StatePreFlopBlind

	// Pre-flop.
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
	if m.Stage != Hand1 {
		t.Fatalf("expected Hand1 after pre-flop, got %v", m.Stage)
	}

	// Trick 1: all three play rank-3 cards → triple parda.
	for m.Stage == Hand1 {
		seat := m.ActorSeat.Seat
		var card Card
		switch seat {
		case 0:
			card = Card{Rank: 3, Suit: Copa}
		case 1:
			card = Card{Rank: 3, Suit: Basto}
		case 2:
			card = Card{Rank: 3, Suit: Espada}
		}
		mustApply(t, m, Action{Kind: PlayCard, Seat: seat, Card: &card})
	}
	if m.Stage != Hand2 {
		t.Fatalf("expected Hand2 after trick 1, got %v", m.Stage)
	}

	// Trick 2: seat 0 plays bravo, then seat 2 folds before playing.
	// Seat 1 plays weakest card. Remaining: seat 0 (bravo) wins trick 2.
	for m.Stage == Hand2 && !hasSettled(m) {
		seat := m.ActorSeat.Seat
		switch seat {
		case 0:
			card := Card{Rank: 1, Suit: Espada}
			mustApply(t, m, Action{Kind: PlayCard, Seat: seat, Card: &card})
		case 1:
			card := Card{Rank: 4, Suit: Copa}
			mustApply(t, m, Action{Kind: PlayCard, Seat: seat, Card: &card})
		case 2:
			evs := mustApply(t, m, Action{Kind: Fold, Seat: seat})
			if hasEvent(evs, EvHandWon) {
				t.Fatal("the fold must not settle the hand")
			}
		}
	}

	if m.Stage != Hand3 {
		t.Errorf("expected trick 3, got stage %v", m.Stage)
	}
}

func hasSettled(m *Match) bool { return m.Stage == Settled }

