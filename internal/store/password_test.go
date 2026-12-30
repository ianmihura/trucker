package store

import "testing"

func TestPassword(t *testing.T) {
	t.Parallel()
	// Computed with Python's hashlib, to check the format and the algorithm.
	const known = "pbkdf2-sha256 1000 MDEyMzQ1Njc4OWFiY2RlZg Qb9EIBUcP8y4s4FDMqzYPzy6yVs4XP0fa18jYsEZAQY"
	if !passwordMatches(known, "contraseña") {
		t.Error("the known hash does not match")
	}

	a, err := hashPassword("contraseña")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := hashPassword("contraseña")
	if a == b {
		t.Error("two hashes share a salt")
	}
	if !passwordMatches(a, "contraseña") || passwordMatches(a, "contraseñA") || passwordMatches(a, "") {
		t.Errorf("wrong answer for %s", a)
	}
	for _, bad := range []string{"", "$2a$10$abc", "pbkdf2-sha256 1 AAAA ", "pbkdf2-sha256 1 AAAA AAAA", "pbkdf2-sha256 x AAAA AAAA"} {
		if passwordMatches(bad, "") {
			t.Errorf("%q matches", bad)
		}
	}
}
