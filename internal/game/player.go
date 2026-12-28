package game

// PlayerState holds one player's in-game data for the current hand.
type PlayerState struct {
	ID                string
	Name              string
	Seat              uint8
	Chips             int
	Hand              []Card // hidden from opponents when projected
	Played            []Card // face-up; retained after fold (greyed by client)
	Folded            bool   // folded truco: no cards, no main pot
	EnvidoFolded      bool   // out of the envido pot; a truco fold sets this too, unless the pot is carried
	EnvidoCommitted   int    // total chips put into the envido pot this hand (incl. envido blind)
	EnvidoActed       bool   // has taken any envido action (check/call/raise/fold) this hand
	BetThisRound      int    // chips committed in the current betting round
	EnvidoBlind       int    // pre-paid envido blind; credited against envido owed
	CommittedThisHand int    // total chips committed since StartHand (for side pots)
}
