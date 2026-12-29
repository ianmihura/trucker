package game

// ActionKind identifies the type of action a player is taking.
type ActionKind uint8

const (
	PlayCard    ActionKind = iota
	Check                  // no bet when no raise is outstanding
	Call                   // match current bet
	Raise                  // increase the bet (truco main pot)
	Fold                   // leave the hand
	RaiseTruco             // initiate/escalate truco bet from Playing state
	RaiseEnvido            // open envido betting from Playing state
	Sit                    // spectator requests to sit at a seat
	Restart                // clear the table after a game over; see Match.Restart
	Leave                  // give up the seat; see Match.Leave
	Back                   // the player is here again; see Match.Back
)

// Action is the single input type for Match.Apply.
// Seat is attached server-side from the authenticated session; clients never set it.
type Action struct {
	Kind   ActionKind
	Seat   uint8
	Card   *Card // PlayCard
	Amount int   // Raise, RaiseEnvido

	// Server-side context attached before Apply
	PlayerID   string
	PlayerName string
}
