package game

import "trucker/internal/card"

// Type aliases — game code uses these names; the underlying type lives in internal/card.
type (
	Suit = card.Suit
	Rank = card.Rank
	Card = card.Card

	Seat    = card.Seat
	OptSeat = card.OptSeat
)

// NoSeat is the missing seat.
var NoSeat = card.NoSeat

// At returns s as a seat that is there.
func At(s Seat) OptSeat { return card.At(s) }

// Suit constants re-exported for convenience.
const (
	Espada = card.Espada
	Basto  = card.Basto
	Oro    = card.Oro
	Copa   = card.Copa
	Pieza  = card.Pieza
)

// UY returns a copy of c with its suit set to Pieza if the muestra promotes it.
func UY(c, muestra Card) Card { return card.UY(c, muestra) }
