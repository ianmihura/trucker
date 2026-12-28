package bot

import (
	"testing"

	"trucker/internal/game"
)

// plain has no bluffs and no errors, to test the policy alone.
var plain = style{edge: 1.25}

// preFlop is a heads-up truco decision facing a bet, with 50 BB stacks.
func preFlop(hand []game.Card, mine, theirs int) BotView {
	return BotView{
		YourHand:     hand,
		ValidActions: []game.ActionKind{game.Fold, game.Call, game.Raise},
		Seats: []SeatSummary{
			{Seat: 0, Chips: 1000 - mine, BetThisRound: mine},
			{Seat: 1, Chips: 1000 - theirs, BetThisRound: theirs, CardCount: 3},
		},
		Stage:      game.PreFlop,
		StateID:    game.StateTrucoBetting,
		BB:         20,
		CurrentBet: theirs,
		Pots:       BotPots{Main: mine + theirs},
	}
}

// Raises go open, 3-bet, 4-bet, all-in. Each is a multiple of the last.
func TestRaiseSizes(t *testing.T) {
	for _, tt := range []struct {
		name               string
		mine, theirs, want int
	}{
		{"open", 10, 20, 60},
		{"3-bet", 20, 60, 180},
		{"4-bet", 60, 180, 450},
		{"5-bet is all-in", 180, 450, 1000},
		{"after a minimum raise", 20, 40, 120},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := plain.bet(preFlop(strongHand(), tt.mine, tt.theirs))
			if got.Kind != game.Raise || got.Amount != tt.want {
				t.Errorf("got kind %v to %d, want Raise to %d", got.Kind, got.Amount, tt.want)
			}
		})
	}
}

// The bigger the bet, the better the hand it takes to stay in.
func TestBiggerBetsNeedBetterHands(t *testing.T) {
	good := []game.Card{{Rank: 7, Suit: game.Oro}, {Rank: 3, Suit: game.Oro}, {Rank: 5, Suit: game.Copa}}
	facing := func(mine, theirs int) game.ActionKind {
		return plain.bet(preFlop(good, mine, theirs)).Kind
	}
	if got := facing(10, 20); got != game.Raise {
		t.Errorf("unopened: got %v, want Raise", got)
	}
	if got := facing(20, 60); got == game.Fold {
		t.Error("folded a good hand to an open")
	}
	if got := facing(60, 1000); got != game.Fold {
		t.Errorf("facing all-in: got %v, want Fold", got)
	}
}

// Three cards that may become piezas are worth a call with a muestra only.
func TestPlaysForPiezas(t *testing.T) {
	hand := []game.Card{{Rank: 2, Suit: game.Oro}, {Rank: 4, Suit: game.Copa}, {Rank: 5, Suit: game.Basto}}
	folds := func(withMuestra bool) int {
		view := preFlop(hand, 20, 60)
		view.WithMuestra = withMuestra
		n := 0
		for range 100 {
			if plain.bet(view).Kind == game.Fold {
				n++
			}
		}
		return n
	}
	if n := folds(true); n > 10 {
		t.Errorf("with a muestra: folded %d of 100", n)
	}
	if n := folds(false); n < 80 {
		t.Errorf("without: folded %d of 100, want most", n)
	}
}

// A misread moves the equity, but only within the bot's noise.
func TestNoise(t *testing.T) {
	view := preFlop(strongHand(), 60, 180) // equity is 1 without noise
	low, high := 2.0, 0.0
	for range 200 {
		e := style{noise: 0.3}.read(view, false).equity
		low, high = min(low, e), max(high, e)
	}
	if low < 0.65 || low > 0.8 || high < 1.2 || high > 1.3 {
		t.Errorf("equity from %.2f to %.2f, want about 0.7 to 1.3", low, high)
	}
}

func TestEquity(t *testing.T) {
	nuts := []game.Card{{Rank: 1, Suit: game.Espada}, {Rank: 1, Suit: game.Basto}, {Rank: 7, Suit: game.Espada}}
	for _, tt := range []struct {
		name     string
		hand     []game.Card
		picks    int
		envido   bool
		low, top float64
	}{
		{"best truco hand", nuts, 16, false, 1, 1},
		{"worst truco hand", []game.Card{{Rank: 4, Suit: game.Copa}, {Rank: 4, Suit: game.Oro}, {Rank: 4, Suit: game.Basto}}, 1, false, 0, 0.05},
		{"envido 33", highEnvidoHand(), 1, true, 0.85, 1},
		{"envido 1", lowEnvidoHand(), 1, true, 0, 0.1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			v := preFlop(tt.hand, 20, 20)
			if got := equity(v, v.Seats[1:], []int{tt.picks}, !tt.envido, tt.envido); got < tt.low || got > tt.top {
				t.Errorf("equity = %.2f, want %.2f to %.2f", got, tt.low, tt.top)
			}
		})
	}
}
