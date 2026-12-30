// Package card defines the base card types shared by game and rules.
// Neither game nor rules own Card; both import this package.
package card

import "fmt"

type Suit uint8

const (
	Espada Suit = 'e'
	Basto  Suit = 'b'
	Oro    Suit = 'o'
	Copa   Suit = 'c'
	Pieza  Suit = 'p'
)

func (s Suit) String() string {
	switch s {
	case Espada:
		return "espada"
	case Basto:
		return "basto"
	case Oro:
		return "oro"
	case Copa:
		return "copa"
	case Pieza:
		return "pieza"
	}
	return "unknown"
}

func (s Suit) MarshalText() ([]byte, error) {
	return []byte(s.String()), nil
}

func (s *Suit) UnmarshalText(b []byte) error {
	switch string(b) {
	case "espada":
		*s = Espada
	case "basto":
		*s = Basto
	case "oro":
		*s = Oro
	case "copa":
		*s = Copa
	case "pieza":
		*s = Pieza
	default:
		return fmt.Errorf("unknown suit: %q", string(b))
	}
	return nil
}

// Rank is 1–7, 10–12 (Spanish deck has no 8 or 9).
type Rank uint8

// Card is a Spanish-deck card. JSON uses lowercase string suit and integer rank.
type Card struct {
	Rank Rank `json:"rank"`
	Suit Suit `json:"suit"`
}

func (c Card) String() string {
	return fmt.Sprintf("%d-%s", c.Rank, c.Suit)
}

// UY returns c as a Pieza if the muestra makes it one, and unchanged otherwise.
// Pieza cards of ranks 2, 4, 5, 10, 11 (same suit as muestra) are elevated;
// when the muestra itself has one of those ranks, the 12 takes its place, rank included.
func UY(c, muestra Card) Card {
	out := c
	if muestra.Suit == c.Suit {
		switch c.Rank {
		case 2, 4, 5, 10, 11:
			out.Suit = Pieza
		case 12:
			switch muestra.Rank {
			case 2, 4, 5, 10, 11:
				out = Card{Rank: muestra.Rank, Suit: Pieza}
			}
		}
	}
	return out
}

// TrickResult records the outcome of a single trick.
type TrickResult struct {
	Outcome TrickOutcome
	Cards   []Card // Cards[seat] = card played; zero value if seat folded before this trick
}

// TrickOutcomeKind says how a trick ended.
type TrickOutcomeKind uint8

const (
	Unresolved TrickOutcomeKind = iota // still in play
	Won
	Parda // tied
)

// TrickOutcome is the result of a trick.
type TrickOutcome struct {
	Kind   TrickOutcomeKind
	Winner Seat // only when Won
}
