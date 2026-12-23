package bot

import (
	"trucker/internal/game"
	"trucker/internal/game/rules"
)

// BotView is the bot's permitted view of the game — exactly what the per-seat
// JSON snapshot exposes. The brain cannot see opponents' hands or the deck.
type BotView struct {
	YourSeat     uint8
	YourHand     []game.Card
	ValidActions []game.ActionKind
	Seats        []SeatSummary
	Pots         BotPots
	Stage        game.Stage
	StateID      game.StateID
	ActorSeat    uint8
	BB           int
	CurrentBet   int // bet to match in the current betting round
}

type SeatSummary struct {
	Seat         uint8
	Chips        int
	CardCount    int
	Played       []game.Card
	Folded       bool
	BetThisRound int
}

type BotPots struct {
	Main   int
	Envido int
}

// getFullHand reconstructs the bot's complete original hand for envido calculation
// This combines both played cards and remaining cards to ensure fair scoring
func getFullHand(view BotView) []game.Card {
	// Find the bot's own played cards
	var playedCards []game.Card
	for _, seat := range view.Seats {
		if seat.Seat == view.YourSeat {
			playedCards = seat.Played
			break
		}
	}
	
	// Reconstruct full hand: played + remaining
	fullHand := make([]game.Card, 0, len(playedCards)+len(view.YourHand))
	fullHand = append(fullHand, playedCards...)
	fullHand = append(fullHand, view.YourHand...)
	return fullHand
}

// TrickPosition represents the current state of tricks won/lost
type TrickPosition struct {
	MyWins    int        // Tricks I've won
	OppWins   int        // Best opponent's tricks won
	Remaining int        // Tricks left to play
	Status    GameStatus // Overall position assessment
}

// GameStatus represents the bot's strategic position
type GameStatus int

const (
	AlreadyWon    GameStatus = iota // I've won 2+ tricks
	Dominant                        // I'm ahead 1-0
	Competitive                     // Tied or close
	Disadvantaged                   // Behind but recoverable
	Desperate                       // Must win everything remaining
)

// fullHandStrength calculates hand strength using complete original hand
func fullHandStrength(view BotView) float64 {
	fullHand := getFullHand(view)
	if len(fullHand) == 0 {
		return 0
	}
	
	total := 0.0
	for _, c := range fullHand {
		total += cardStrength(c)
	}
	return total / float64(len(fullHand))
}

// assessTrickPosition evaluates the current trick situation
func assessTrickPosition(view BotView) TrickPosition {
	myWins, oppWins := calculateTricksWon(view)
	remaining := 3 - myWins - oppWins
	status := determineGameStatus(myWins, oppWins, remaining)
	
	return TrickPosition{
		MyWins:    myWins,
		OppWins:   oppWins,
		Remaining: remaining,
		Status:    status,
	}
}

// calculateTricksWon counts completed tricks won by bot vs best opponent
func calculateTricksWon(view BotView) (mine, theirs int) {
	mySeat := view.YourSeat
	
	// Get my played cards
	var myPlayed []game.Card
	for _, s := range view.Seats {
		if s.Seat == mySeat {
			myPlayed = s.Played
			break
		}
	}
	
	// For each trick I've played into
	for trickIdx := range myPlayed {
		myCard := myPlayed[trickIdx]
		myPower := rules.TRUCO[myCard]
		
		// Find best opponent card in this trick
		bestOppPower := uint8(0)
		hasOpponent := false
		
		for _, s := range view.Seats {
			if s.Seat != mySeat && !s.Folded && len(s.Played) > trickIdx {
				oppCard := s.Played[trickIdx]
				oppPower := rules.TRUCO[oppCard]
				if oppPower > bestOppPower {
					bestOppPower = oppPower
				}
				hasOpponent = true
			}
		}
		
		// Only count completed tricks (where opponents have played)
		if hasOpponent {
			if myPower > bestOppPower {
				mine++
			} else if bestOppPower > myPower {
				theirs++
			}
			// Ties don't count for either side
		}
	}
	
	return mine, theirs
}

// determineGameStatus assesses the strategic position based on trick counts
func determineGameStatus(myWins, oppWins, remaining int) GameStatus {
	// Need 2 tricks to win in best-of-3
	if myWins >= 2 {
		return AlreadyWon
	}
	if oppWins >= 2 {
		return Desperate
	}
	if myWins == 1 && oppWins == 0 {
		return Dominant // 1-0, need 1 more out of 2
	}
	if myWins == 0 && oppWins == 1 {
		return Disadvantaged // 0-1, must win next 2
	}
	if myWins == 1 && oppWins == 1 {
		return Competitive // 1-1, winner-takes-all
	}
	// 0-0 starting position
	return Competitive
}

// getTrucoDecisionThreshold returns context-aware folding threshold
func getTrucoDecisionThreshold(position TrickPosition, stage game.Stage) float64 {
	switch position.Status {
	case AlreadyWon:
		return 0 // Never fold when already won
	case Dominant:
		return 0.25 // Very aggressive when ahead 1-0
	case Competitive:
		if stage == game.PreFlop {
			return 0.40 // Moderate pre-flop
		}
		return 0.45 // Slightly conservative mid-hand when tied
	case Disadvantaged:
		return 0.65 // Conservative when behind 0-1
	case Desperate:
		return 0.75 // Very conservative in must-win scenarios
	}
	return 0.50 // Default fallback
}

// maxRaiseBB caps how far bots push a betting round. Without it two strong
// bots re-raise each other until one is all-in, one think delay per raise.
const maxRaiseBB = 8

// canRaise reports whether Raise is offered and the round is still below the cap.
func canRaise(view BotView) bool {
	return contains(view.ValidActions, game.Raise) && view.CurrentBet < maxRaiseBB*view.BB
}

// bestOpponentCard returns the strongest card an active opponent has played
// in the current trick, or nil when the bot leads.
func bestOpponentCard(view BotView) *game.Card {
	trickIdx := trickIndex(view.Stage)
	var best *game.Card
	for _, s := range view.Seats {
		if s.Seat == view.YourSeat || s.Folded || len(s.Played) <= trickIdx {
			continue
		}
		c := s.Played[trickIdx]
		if best == nil || rules.Beats(c, *best) {
			best = &c
		}
	}
	return best
}

// Brain decides the next action given the bot's permitted view of the game.
// Decide must return an action whose Kind is in view.ValidActions.
// If it returns an invalid kind the room will send back an ERROR and the bot
// retries on the next snapshot — no crash.
type Brain interface {
	Decide(view BotView) game.Action
}
