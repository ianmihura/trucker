package rules

import (
	"testing"
	"trucker/internal/card"
)

func cards(ss ...card.Card) []card.Card { return ss }

func mkResult(cards []card.Card) card.TrickResult {
	return card.TrickResult{Cards: cards}
}

// s shorthand: seat, rank, suit
func c(suit card.Suit, rank card.Rank) card.Card { return card.Card{Suit: suit, Rank: rank} }

var (
	// convenient shorthands
	sp1  = c(card.Espada, 1) // bravo #1
	ba1  = c(card.Basto, 1)  // bravo #2
	sp7  = c(card.Espada, 7) // bravo #3
	or7  = c(card.Oro, 7)    // bravo #4
	ba3  = c(card.Basto, 3)  // best regular
	co3  = c(card.Copa, 3)
	or3  = c(card.Oro, 3)
	sp3  = c(card.Espada, 3)
	co2  = c(card.Copa, 2)
	ba2  = c(card.Basto, 2)
	co4  = c(card.Copa, 4)
	sp4  = c(card.Espada, 4)
	zero = card.Card{} // not played
)

func TestTrickWinner_Basic(t *testing.T) {
	tests := []struct {
		name       string
		plays      []card.Card
		wantWinner uint8
		wantParda  bool
	}{
		{"single player", cards(ba3), 0, false},
		{"bravo beats regular", cards(sp1, ba3), 0, false},
		{"regular loses to bravo", cards(ba3, sp1), 1, false},
		{"7-Espada beats 3-Basto", cards(ba3, sp7), 1, false},
		{"same rank parda", cards(ba3, co3), Parda, true},
		{"three players, one bravo wins", cards(ba3, sp1, co2), 1, false},
		{"one slot empty (not played)", cards(sp1, zero, ba3), 0, false},
		{"all empty → parda", cards(zero, zero), Parda, true},
		{"7-Oro vs 3-Basto: bravo wins", cards(co3, or7), 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, p := TrickWinner(tt.plays)
			if p != tt.wantParda {
				t.Errorf("parda=%v want %v", p, tt.wantParda)
			}
			if !tt.wantParda && w != tt.wantWinner {
				t.Errorf("winner=%d want %d", w, tt.wantWinner)
			}
		})
	}
}

func TestTrickWinner_PiezaBeatsRegular(t *testing.T) {
	// rank-4 Copa becomes pieza when muestra is Copa; piezas outrank bravos and regulars.
	// The caller transforms cards via card.UY before passing to TrickWinner.
	muestra := card.Card{Suit: card.Copa, Rank: 7}
	pieza4 := card.UY(c(card.Copa, 4), muestra) // → {4, Pieza}, TRUCO score 18
	regular3 := ba3                             // TRUCO score 10

	w, p := TrickWinner([]card.Card{regular3, pieza4})
	if p || w != 1 {
		t.Errorf("pieza-4 should beat regular-3: winner=%d parda=%v", w, p)
	}
}

func TestTrickWinner_FourPlayers(t *testing.T) {
	// seat0=or7, seat1=ba3, seat2=co2, seat3=sp3
	plays := []card.Card{or7, ba3, co2, sp3}
	w, p := TrickWinner(plays)
	if p || w != 0 {
		t.Errorf("or7 (bravo) should win: winner=%d parda=%v", w, p)
	}
}

func TestHandWinner_ClearMajority(t *testing.T) {
	// seat 0 wins tricks 1 and 2, seat 1 wins trick 3
	tricks := [3]card.TrickResult{
		{Cards: []card.Card{sp1, ba3}}, // seat 0 wins
		{Cards: []card.Card{sp7, co2}}, // seat 0 wins
		{Cards: []card.Card{co4, or3}}, // seat 1 wins
	}
	folded := []bool{false, false}
	got := HandWinner(tricks, folded)
	if len(got) != 1 || got[0] != 0 {
		t.Errorf("expected winner seat 0, got %v", got)
	}
}

func TestHandWinner_Trick1Parda_Trick2Decides(t *testing.T) {
	// Trick 1: ba3 vs co3 (parda). Trick 2: seat 1 wins. Trick 3: seat 0 wins.
	tricks := [3]card.TrickResult{
		{Cards: []card.Card{ba3, co3}}, // parda
		{Cards: []card.Card{co4, or3}}, // seat 1 wins
		{Cards: []card.Card{sp7, ba2}}, // seat 0 wins
	}
	folded := []bool{false, false}
	got := HandWinner(tricks, folded)
	if len(got) != 1 || got[0] != 1 {
		t.Errorf("expected winner seat 1 (trick2 winner after trick1 parda), got %v", got)
	}
}

func TestHandWinner_Tricks1And2Parda_Trick3Decides(t *testing.T) {
	tricks := [3]card.TrickResult{
		{Cards: []card.Card{ba3, co3}}, // parda (both rank 3)
		{Cards: []card.Card{co2, ba2}}, // parda (both rank 2)
		{Cards: []card.Card{sp1, ba3}}, // seat 0 wins (bravo)
	}
	folded := []bool{false, false}
	got := HandWinner(tricks, folded)
	if len(got) != 1 || got[0] != 0 {
		t.Errorf("expected winner seat 0 (trick3 winner), got %v", got)
	}
}

func TestHandWinner_Trick2Parda_Trick1Wins(t *testing.T) {
	tricks := [3]card.TrickResult{
		{Cards: []card.Card{sp1, ba3}}, // seat 0 wins
		{Cards: []card.Card{ba3, co3}}, // parda
		{Cards: []card.Card{or3, sp3}}, // parda
	}
	folded := []bool{false, false}
	got := HandWinner(tricks, folded)
	if len(got) != 1 || got[0] != 0 {
		t.Errorf("expected winner seat 0 (trick1 winner, trick2+3 parda), got %v", got)
	}
}

func TestHandWinner_Trick3Parda_Trick1Wins(t *testing.T) {
	tricks := [3]card.TrickResult{
		{Cards: []card.Card{sp1, ba3}}, // seat 0 wins
		{Cards: []card.Card{or3, co2}}, // seat 1 wins
		{Cards: []card.Card{ba3, co3}}, // parda
	}
	folded := []bool{false, false}
	got := HandWinner(tricks, folded)
	if len(got) != 1 || got[0] != 0 {
		t.Errorf("expected winner seat 0 (trick3 parda → trick1 winner), got %v", got)
	}
}

func TestHandWinner_TripleParda(t *testing.T) {
	// 3 players: seat 0 wins t1, seat 1 wins t2, seat 2 wins t3
	tricks := [3]card.TrickResult{
		{Cards: []card.Card{sp1, ba3, co2}}, // seat 0 (bravo)
		{Cards: []card.Card{co4, or3, sp4}}, // seat 1 (rank 3)
		{Cards: []card.Card{co4, sp4, ba3}}, // seat 2 (rank 3)
	}
	folded := []bool{false, false, false}
	got := HandWinner(tricks, folded)
	if len(got) != 3 {
		t.Errorf("expected triple parda (3 winners), got %v", got)
	}
	// Must contain seats 0, 1, 2
	seen := make(map[uint8]bool)
	for _, s := range got {
		seen[s] = true
	}
	for _, seat := range []uint8{0, 1, 2} {
		if !seen[seat] {
			t.Errorf("seat %d missing from triple parda result %v", seat, got)
		}
	}
}

func TestHandWinner_AllParda_SplitsNonFolded(t *testing.T) {
	// All three tricks parda → split among non-folded players.
	tricks := [3]card.TrickResult{
		{Cards: []card.Card{ba3, co3, sp3}},                         // parda (all rank 3)
		{Cards: []card.Card{co2, ba2, {Suit: card.Oro, Rank: 2}}},   // parda
		{Cards: []card.Card{co4, sp4, {Suit: card.Basto, Rank: 4}}}, // parda
	}
	folded := []bool{false, false, true}
	got := HandWinner(tricks, folded)
	// seat 2 is folded; should split between 0 and 1
	if len(got) != 2 {
		t.Fatalf("expected 2 winners, got %v", got)
	}
	seen := make(map[uint8]bool)
	for _, s := range got {
		seen[s] = true
	}
	if !seen[0] || !seen[1] {
		t.Errorf("expected seats 0 and 1 in all-parda split, got %v", got)
	}
}

func TestHandWinner_FoldedPlayerTrickReverts(t *testing.T) {
	// Seat 0 wins trick 1 with bravo, but then folds.
	// Seat 1 and 2 compete; trick 1 should revert to next-best among non-folded.
	// Plays in trick 1: seat0=sp1(bravo), seat1=ba3, seat2=co2
	// Without fold: seat0 wins. With fold[0]=true: seat1 (rank 3) wins trick1.
	tricks := [3]card.TrickResult{
		{Cards: []card.Card{sp1, ba3, co2}},  // seat0 wins normally
		{Cards: []card.Card{zero, or3, sp3}}, // trick 2: parda between seat1 and seat2
		{Cards: []card.Card{zero, co2, ba3}}, // trick 3: seat2 wins
	}
	folded := []bool{true, false, false}
	got := HandWinner(tricks, folded)
	// Effective: t1→seat1 (ba3 beats co2), t2→parda, t3→seat2
	// parda in t2 → trick1 winner wins → seat1
	if len(got) != 1 || got[0] != 1 {
		t.Errorf("expected winner seat 1 after seat 0 folded, got %v", got)
	}
}
