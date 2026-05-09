package game

import (
	"math/rand/v2"
	"testing"
)

func TestNewDeck(t *testing.T) {
	deck := NewDeck()
	if len(deck) != 40 {
		t.Fatalf("expected 40 cards, got %d", len(deck))
	}
	// All cards unique.
	seen := make(map[Card]bool)
	for _, c := range deck {
		if seen[c] {
			t.Errorf("duplicate card: %v", c)
		}
		seen[c] = true
		// Valid rank (no 8 or 9).
		if c.Rank == 8 || c.Rank == 9 || c.Rank == 0 || c.Rank > 12 {
			t.Errorf("invalid rank %d in deck", c.Rank)
		}
	}
}

func TestShuffle(t *testing.T) {
	rng := rand.New(rand.NewPCG(42, 0))
	deck := NewDeck()
	shuffled := Shuffle(deck, rng)
	if len(shuffled) != 40 {
		t.Fatalf("shuffle changed length: %d", len(shuffled))
	}
	// Original deck unchanged.
	if deck[0] == shuffled[0] && deck[1] == shuffled[1] && deck[2] == shuffled[2] {
		t.Log("warning: first 3 cards unchanged (unlikely but possible)")
	}
	// All original cards present.
	orig := make(map[Card]bool)
	for _, c := range deck {
		orig[c] = true
	}
	for _, c := range shuffled {
		if !orig[c] {
			t.Errorf("unknown card after shuffle: %v", c)
		}
	}
}

func TestDeal(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 0))
	deck := Shuffle(NewDeck(), rng)

	result := Deal(deck, 4, true)
	if len(result.Hands) != 4 {
		t.Fatalf("expected 4 hands, got %d", len(result.Hands))
	}
	for i, h := range result.Hands {
		if len(h) != 3 {
			t.Errorf("hand %d has %d cards, want 3", i, len(h))
		}
	}
	if result.Muestra == nil {
		t.Error("expected muestra card")
	}
	// 4*3 + 1 muestra = 13 cards dealt; 27 remain.
}

func TestDeal_NoMuestra(t *testing.T) {
	deck := NewDeck()
	result := Deal(deck, 3, false)
	if result.Muestra != nil {
		t.Error("expected nil muestra")
	}
}

func TestSuit_TextRoundtrip(t *testing.T) {
	for _, suit := range []string{"espada", "basto", "oro", "copa"} {
		var s Suit
		if err := s.UnmarshalText([]byte(suit)); err != nil {
			t.Errorf("UnmarshalText(%s): %v", suit, err)
		}
		b, err := s.MarshalText()
		if err != nil {
			t.Errorf("MarshalText(%s): %v", suit, err)
		}
		if string(b) != suit {
			t.Errorf("MarshalText(%s) = %q", suit, string(b))
		}
	}
}
