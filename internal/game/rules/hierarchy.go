package rules

import "trucker/internal/card"

// maps every card to a relative score for game truco:
// - if TRUCO[i] > TRUCO[j], then i beats j in truco
// - same score tie
var TRUCO = map[card.Card]uint8{
	{2, 'p'}:  19,
	{4, 'p'}:  18,
	{5, 'p'}:  17,
	{11, 'p'}: 16,
	{10, 'p'}: 15,
	{1, 'e'}:  14,
	{1, 'b'}:  13,
	{7, 'e'}:  12,
	{7, 'o'}:  11,
	{3, 'e'}:  10, {3, 'b'}: 10, {3, 'o'}: 10, {3, 'c'}: 10,
	{2, 'e'}: 9, {2, 'b'}: 9, {2, 'o'}: 9, {2, 'c'}: 9,
	{1, 'c'}: 8, {1, 'o'}: 8,
	{12, 'e'}: 7, {12, 'b'}: 7, {12, 'o'}: 7, {12, 'c'}: 7,
	{11, 'e'}: 6, {11, 'b'}: 6, {11, 'o'}: 6, {11, 'c'}: 6,
	{10, 'e'}: 5, {10, 'b'}: 5, {10, 'o'}: 5, {10, 'c'}: 5,
	{7, 'c'}: 4, {7, 'b'}: 4,
	{6, 'e'}: 3, {6, 'b'}: 3, {6, 'o'}: 3, {6, 'c'}: 3,
	{5, 'e'}: 2, {5, 'b'}: 2, {5, 'o'}: 2, {5, 'c'}: 2,
	{4, 'e'}: 1, {4, 'b'}: 1, {4, 'o'}: 1, {4, 'c'}: 1,
}

func cardPower(c card.Card) uint8 {
	return TRUCO[c]
}

// Beats reports whether card a beats card b in a trick.
// Returns false for a tie (parda); use Parda to detect ties.
func Beats(a, b card.Card) bool {
	return cardPower(a) > cardPower(b)
}

// Tied reports whether a and b tie in a trick (parda).
func Tied(a, b card.Card) bool {
	return cardPower(a) == cardPower(b)
}
