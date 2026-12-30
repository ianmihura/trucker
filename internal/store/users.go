package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// SessionLife is how long a login lasts.
const SessionLife = 30 * 24 * time.Hour

var (
	ErrUsernameTaken = errors.New("username taken")
	ErrBadLogin      = errors.New("wrong username or password")
	ErrNoSession     = errors.New("no session")
)

// User is who holds a session: an account, or a guest with only a name.
type User struct {
	ID       string
	Username string
	IsAdmin  bool
}

// CreateUser adds a user, or returns ErrUsernameTaken.
func (s *Store) CreateUser(ctx context.Context, username, password string) (User, error) {
	hash, err := hashPassword(password)
	if err != nil {
		return User{}, err
	}
	u := User{Username: username}
	err = s.pool.QueryRow(ctx,
		`INSERT INTO users (username, password_hash) VALUES ($1, $2) RETURNING id::text`,
		username, hash).Scan(&u.ID)
	if pgErr := (*pgconn.PgError)(nil); errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return User{}, ErrUsernameTaken
	}
	return u, err
}

// CheckPassword returns the user, or ErrBadLogin.
func (s *Store) CheckPassword(ctx context.Context, username, password string) (User, error) {
	var u User
	var hash string
	err := s.pool.QueryRow(ctx,
		`SELECT id::text, username, is_admin, password_hash FROM users WHERE lower(username) = lower($1)`,
		username).Scan(&u.ID, &u.Username, &u.IsAdmin, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrBadLogin
	}
	if err != nil {
		return User{}, err
	}
	if !passwordMatches(hash, password) {
		return User{}, ErrBadLogin
	}
	return u, nil
}

// CreateSession logs the user in and returns the token for the cookie. It ends
// the user's other sessions: two devices would fight for one seat. The database
// keeps only a hash of the token.
func (s *Store) CreateSession(ctx context.Context, userID string) (string, error) {
	token := rand.Text()
	hash := sha256.Sum256([]byte(token))
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1 OR expires_at < now()`, userID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
			hash[:], userID, time.Now().Add(SessionLife))
		return err
	})
	return token, err
}

// CreateGuestSession lets a visitor play with only a name. Guests are not in the
// users table, so two can share a name.
func (s *Store) CreateGuestSession(ctx context.Context, name string) (string, error) {
	token := rand.Text()
	hash := sha256.Sum256([]byte(token))
	_, err := s.pool.Exec(ctx, `INSERT INTO sessions (token_hash, guest_name, expires_at) VALUES ($1, $2, $3)`,
		hash[:], name, time.Now().Add(SessionLife))
	return token, err
}

// UserBySession returns the user who holds the token, or ErrNoSession.
func (s *Store) UserBySession(ctx context.Context, token string) (User, error) {
	var u User
	hash := sha256.Sum256([]byte(token))
	err := s.pool.QueryRow(ctx,
		`SELECT coalesce(u.id::text, 'guest-' || left(encode(s.token_hash, 'hex'), 32)),
		        coalesce(u.username, s.guest_name), coalesce(u.is_admin, false)
		 FROM sessions s LEFT JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = $1 AND s.expires_at > now()`,
		hash[:]).Scan(&u.ID, &u.Username, &u.IsAdmin)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNoSession
	}
	return u, err
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	hash := sha256.Sum256([]byte(token))
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hash[:])
	return err
}
