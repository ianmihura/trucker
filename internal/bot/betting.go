package bot

import (
	"math/rand/v2"

	"trucker/internal/game"
)

// style is a bot's betting character. The policy itself is the same for all.
type style struct {
	loose float64 // added to the estimated equity: more calls, and more raises unless edge goes up too
	bluff float64 // chance to bet a hand that is not worth a value bet
	edge  float64 // how far above a fair share of the pot a hand must be to raise for value
	noise float64 // how wrong the bot reads its equity: 0.2 is up to 20% either way. Above 0.5 it may fold a sure win
}

// times scales the style's aggression by f. Heads-up, a sure win is worth an edge
// of 2, so edge moves toward 2 as f goes to 0.
func (s style) times(f float64) style {
	s.loose *= f
	s.bluff *= f
	s.edge = 2 - (2-s.edge)*f
	return s
}

const (
	// commitShare is the part of the stack past which a raise goes all-in instead.
	commitShare = 0.5
	// piezaHope is added pre-flop for each card the muestra could turn into a
	// pieza, split among the players. Equity deals the muestra too, but misses
	// that the bot can bet when a pieza comes and get out when it does not.
	piezaHope = 0.05
)

// spot is one betting decision, for either pot.
type spot struct {
	equity    float64 // expected share of the pot against the opponents' likely hands
	players   int     // contesting the pot, the bot included
	pot       int     // with half the calls still to come: not everyone behind will pay
	bet       int     // the bet to match this round
	owed      int     // what a call costs
	level     int     // size of the bet faced: 0 none, 1 an open, 2 a 3-bet, 3 a 4-bet, 4 more
	raiseTo   int     // a full-sized raise
	effective int     // most the bot can win or lose this round
}

// bet decides a truco or envido betting round.
func (s style) bet(view BotView) game.Action {
	sp := s.read(view, view.StateID == game.StateEnvidoBetting)
	equity := sp.equity + s.loose

	if contains(view.ValidActions, game.Raise) && sp.effective > sp.bet && s.wantsRaise(sp) {
		return game.Action{Kind: game.Raise, Amount: sp.raiseTo}
	}
	if sp.owed <= 0 {
		return game.Action{Kind: game.Check}
	}
	price := float64(sp.owed) / float64(sp.pot+sp.owed)
	if equity > price {
		return game.Action{Kind: game.Call}
	}
	return game.Action{Kind: game.Fold}
}

// open decides whether to open a pot before playing a card.
func (s style) open(view BotView) (game.Action, bool) {
	for _, kind := range []game.ActionKind{game.RaiseEnvido, game.RaiseTruco} {
		if !contains(view.ValidActions, kind) {
			continue
		}
		if sp := s.read(view, kind == game.RaiseEnvido); s.wantsRaise(sp) {
			return game.Action{Kind: kind, Amount: sp.raiseTo}, true
		}
	}
	return game.Action{}, false
}

// read is readSpot with the bot's own error in the equity.
func (s style) read(view BotView, envido bool) spot {
	sp := readSpot(view, envido)
	sp.equity *= 1 + s.noise*(2*rand.Float64()-1)
	return sp
}

func (s style) wantsRaise(sp spot) bool {
	if (sp.equity+s.loose)*float64(sp.players) > s.edge {
		return true
	}
	// Bluff only early and cheaply: opens and 3-bets.
	return sp.level <= 1 && sp.raiseTo <= sp.effective/4 && rand.Float64() < s.bluff
}

func readSpot(view BotView, envido bool) spot {
	sp := spot{players: 1, pot: view.Pots.Main, bet: max(view.CurrentBet, maxBetThisRound(view.Seats))}
	if envido {
		sp.pot = view.Pots.Envido
	}

	var me SeatSummary
	var opponents []SeatSummary
	potBefore, theirMax := sp.pot, 0
	for _, s := range view.Seats {
		potBefore -= s.BetThisRound
		switch {
		case s.Seat == view.YourSeat:
			me = s
		case envido && s.EnvidoFolded, !envido && s.Folded:
		default:
			opponents = append(opponents, s)
			theirMax = max(theirMax, s.Chips+s.BetThisRound)
			sp.pot += min(max(sp.bet-s.BetThisRound, 0), s.Chips) / 2
		}
	}
	sp.players += len(opponents)
	sp.owed = min(sp.bet-me.BetThisRound, me.Chips)
	sp.effective = min(me.Chips+me.BetThisRound, theirMax)

	// An open is 3 BB before the cards, and 60% of the pot later.
	preFlopTruco := !envido && view.Stage == game.PreFlop
	openTo := 3 * view.BB
	if !preFlopTruco {
		openTo = max(2*view.BB, potBefore*6/10)
	}

	// Judge a bet by its size, not by how many raises it took: five minimum
	// raises say no more than one normal raise.
	switch bet := float64(sp.bet) / float64(max(openTo, 1)); {
	case sp.bet == 0 || preFlopTruco && sp.bet <= view.BB:
		sp.level, sp.raiseTo = 0, openTo
	case bet <= 1.5:
		sp.level, sp.raiseTo = 1, sp.bet*3
	case bet <= 4:
		sp.level, sp.raiseTo = 2, sp.bet*5/2
	case bet <= 10:
		sp.level, sp.raiseTo = 3, sp.bet*5/2
	default:
		sp.level, sp.raiseTo = 4, sp.bet*5/2
	}
	if float64(sp.raiseTo) >= commitShare*float64(sp.effective) {
		sp.raiseTo = sp.effective
	}

	// A player who paid the current bet, or a big pot before it, has a better hand
	// than a random one.
	picks := make([]int, len(opponents))
	for i, o := range opponents {
		picks[i] = 1
		if view.BB > 0 {
			paid := potBefore / sp.players / view.BB
			if paid >= 4 {
				picks[i] = 2
			}
			if paid >= 15 {
				picks[i] = 3
			}
		}
		if sp.level > 0 && o.BetThisRound >= sp.bet {
			picks[i] = max(picks[i], 1<<sp.level)
		}
	}
	// A cheap pre-flop bet also buys a seat for the envido pot, unless that is
	// already open. A big one leaves no chips to bet later, so only truco counts.
	cheap := preFlopTruco && sp.level <= 1
	both := cheap && !me.EnvidoFolded && view.Pots.Envido <= view.BB
	sp.equity = equity(view, opponents, picks, !envido, envido || both)
	if cheap && view.WithMuestra {
		sp.equity += piezaHope * float64(piezaChances(view.YourHand)) / float64(sp.players)
	}
	return sp
}

// piezaChances counts the cards that become piezas if the muestra shares their suit.
func piezaChances(hand []game.Card) int {
	n := 0
	for _, c := range hand {
		switch c.Rank {
		case 2, 4, 5, 10, 11:
			n++
		}
	}
	return n
}
