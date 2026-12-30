package bot

import (
	"math/rand/v2"
	"slices"

	"trucker/internal/card"
	"trucker/internal/game"
	"trucker/internal/game/rules"
)

const deals = 300

// equity estimates the bot's share of the truco pot, the envido pot, or the mean
// of both, by dealing the unseen cards many times. Opponent i holds the best of picks[i] random hands: 1 is any hand, 4 is
// about the top quarter.
func equity(view BotView, opponents []SeatSummary, picks []int, truco, envido bool) float64 {
	if len(opponents) == 0 {
		return 1
	}
	mine := getFullHand(view)
	played := len(mine) - len(view.YourHand)
	unseen := unseenCards(view, mine)
	envidoOf := envidoStrength
	if view.NoFlor {
		envidoOf = envidoPoints
	}
	strength := trucoStrength
	if envido {
		strength = envidoOf
	}
	if truco && envido {
		strength = func(h []game.Card) float64 { return trucoStrength(h) + envidoOf(h) }
	}

	total := 0.0
	deck := make([]game.Card, len(unseen))
	hands := make([][]game.Card, len(opponents)+1)
	plays := make([]int, len(hands)) // cards each player has on the table
	for range deals {
		copy(deck, unseen)
		rest := deck

		muestra := view.Muestra
		if view.WithMuestra && muestra == nil {
			i := rand.IntN(len(rest))
			m := rest[i]
			muestra = &m
			rest = slices.Delete(rest, i, i+1)
		}

		hands[0], plays[0] = mine, played
		for i, o := range opponents {
			var best []game.Card
			best, rest = bestDeal(rest, o, picks[i], strength)
			hands[i+1], plays[i+1] = best, len(o.Played)
		}
		if view.Muestra == nil && muestra != nil {
			for i := range hands {
				hands[i] = markPiezas(hands[i], muestra)
			}
		}

		if envido {
			total += envidoShare(hands, envidoOf)
		}
		if truco {
			total += trucoShare(hands, plays)
		}
	}
	if truco && envido {
		total /= 2
	}
	return total / deals
}

func unseenCards(view BotView, mine []game.Card) []game.Card {
	seen := slices.Clone(mine)
	for _, s := range view.Seats {
		seen = append(seen, s.Played...)
	}
	deck := game.NewDeck()
	if view.Muestra != nil {
		deck = slices.DeleteFunc(deck, func(c game.Card) bool { return c == *view.Muestra })
		deck = markPiezas(deck, view.Muestra)
	}
	return slices.DeleteFunc(deck, func(c game.Card) bool { return slices.Contains(seen, c) })
}

// bestDeal deals o's hidden cards picks times and keeps the strongest hand. It
// returns the full hand, played cards first, and the cards left in the deck.
func bestDeal(deck []game.Card, o SeatSummary, picks int, strength func([]game.Card) float64) (hand, rest []game.Card) {
	var bestStrength float64
	hidden := min(o.CardCount, len(deck))
	try := make([]game.Card, 0, 3)
	for range picks {
		for i := range hidden {
			j := i + rand.IntN(len(deck)-i)
			deck[i], deck[j] = deck[j], deck[i]
		}
		try = append(append(try[:0], o.Played...), deck[:hidden]...)
		if s := strength(try); hand == nil || s > bestStrength {
			hand, bestStrength = slices.Clone(try), s
		}
	}
	dealt := hand[len(o.Played):]
	return hand, slices.DeleteFunc(deck, func(c game.Card) bool { return slices.Contains(dealt, c) })
}

// trucoStrength ranks a hand for truco: two tricks win, so the third card counts less.
func trucoStrength(hand []game.Card) float64 {
	sum, low := 0.0, 0.0
	for i, c := range hand {
		p := float64(rules.TRUCO[c])
		sum += p
		if i == 0 || p < low {
			low = p
		}
	}
	if len(hand) == 3 {
		sum -= 0.7 * low
	}
	return sum
}

func envidoStrength(hand []game.Card) float64 {
	if rules.HasFlor(hand, nil) {
		return 100 + float64(rules.FlorScore(hand, nil))
	}
	return envidoPoints(hand)
}

// envidoPoints is envidoStrength for rooms without flor.
func envidoPoints(hand []game.Card) float64 {
	return float64(rules.Score(hand, nil))
}

// envidoShare returns what player 0 wins when all hands announce.
func envidoShare(hands [][]game.Card, strength func([]game.Card) float64) float64 {
	mine, ties := strength(hands[0]), 1.0
	for _, h := range hands[1:] {
		switch theirs := strength(h); {
		case theirs > mine:
			return 0
		case theirs == mine:
			ties++
		}
	}
	return 1 / ties
}

// trucoShare plays the hand out with simple card play and returns what player 0
// wins. The first plays[i] cards of hand i are already on the table, in order.
func trucoShare(hands [][]game.Card, plays []int) float64 {
	var tricks [3]card.TrickResult
	left := make([][]game.Card, len(hands))
	for i, h := range hands {
		left[i] = slices.Clone(h[plays[i]:])
	}

	leader := 0
	for t := range tricks {
		cards := make([]game.Card, len(hands))
		var top *game.Card
		for i := range hands {
			if t < plays[i] {
				cards[i] = hands[i][t]
				if top == nil || rules.Beats(cards[i], *top) {
					top = &cards[i]
				}
			}
		}
		for n := range hands {
			i := (leader + n) % len(hands)
			if t < plays[i] || len(left[i]) == 0 {
				continue
			}
			c := pickCard(left[i], top)
			left[i] = slices.DeleteFunc(left[i], func(x game.Card) bool { return x == c })
			cards[i] = c
			if top == nil || rules.Beats(c, *top) {
				top = &cards[i]
			}
		}
		tricks[t].Cards = cards
		if o := rules.Outcome(rules.TrickBest(cards)); o.Kind == card.Won {
			leader = int(o.Winner)
		}
	}

	winners := rules.HandWinner(tricks, make([]bool, len(hands)))
	if !slices.Contains(winners, 0) {
		return 0
	}
	return 1 / float64(len(winners))
}

// pickCard leads the best card, or answers with the weakest one that wins, or
// throws the worst. top is the best card of the trick so far, nil when leading.
func pickCard(hand []game.Card, top *game.Card) game.Card {
	if top == nil {
		return bestCard(hand)
	}
	if c, ok := weakestWinning(hand, *top); ok {
		return c
	}
	return worstCard(hand)
}
