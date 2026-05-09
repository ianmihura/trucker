package server

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"sync"
)

// SessionData holds the authenticated identity of a visitor.
type SessionData struct {
	PlayerID string
	PlayerName     string
}

// SessionStore manages active player sessions in memory.
type SessionStore struct {
	mu   sync.RWMutex
	data map[string]SessionData // token -> data
	rev  map[string]string      // playerID -> token
}

func NewSessionStore() *SessionStore {
	return &SessionStore{
		data: make(map[string]SessionData),
		rev:  make(map[string]string),
	}
}

// GetSession retrieves the data for a given token.
func (s *SessionStore) GetSession(token string) (SessionData, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.data[token]
	return d, ok
}

// CreateSession generates a new token for a player, evicting any existing
// session for that same player ID to prevent multiple active sessions.
func (s *SessionStore) CreateSession(playerID, playerName string) string {
	token := randomToken()
	s.mu.Lock()
	defer s.mu.Unlock()

	// Evict existing token for this player if it exists
	if oldToken, ok := s.rev[playerID]; ok {
		delete(s.data, oldToken)
	}

	s.data[token] = SessionData{PlayerID: playerID, PlayerName: playerName}
	s.rev[playerID] = token
	return token
}

func randomToken() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// SessionFromCookie extracts and validates the session data from a request.
func SessionFromCookie(r *http.Request, store *SessionStore) (SessionData, error) {
	cookie, err := r.Cookie("session")
	if err != nil {
		return SessionData{}, err
	}
	data, ok := store.GetSession(cookie.Value)
	if !ok {
		return SessionData{}, fmt.Errorf("session not found")
	}
	return data, nil
}
