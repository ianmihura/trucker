package store

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
)

// hashRounds is OWASP's number for PBKDF2 with SHA-256. Each hash stores its own
// rounds, so raising this keeps old passwords valid.
const hashRounds = 600_000

// hashPassword returns "pbkdf2-sha256 rounds salt key".
func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := pbkdf2.Key(sha256.New, password, salt, hashRounds, sha256.Size)
	if err != nil {
		return "", err
	}
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("pbkdf2-sha256 %d %s %s", hashRounds, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

func passwordMatches(hash, password string) bool {
	var rounds int
	var salt64, key64 string
	if _, err := fmt.Fscanf(strings.NewReader(hash), "pbkdf2-sha256 %d %s %s", &rounds, &salt64, &key64); err != nil {
		return false
	}
	salt, saltErr := base64.RawStdEncoding.DecodeString(salt64)
	want, keyErr := base64.RawStdEncoding.DecodeString(key64)
	if saltErr != nil || keyErr != nil || len(want) != sha256.Size {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, rounds, sha256.Size)
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}
