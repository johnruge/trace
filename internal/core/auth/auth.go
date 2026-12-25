// Package auth handles the single user's password and login sessions.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const SessionLife = 14 * 24 * time.Hour

var ErrWrongPassword = errors.New("wrong password")

type Auth struct {
	db   *pgxpool.Pool
	hash passwordHash
	// Each password check uses 64 MB, so only a few may run at once.
	checks chan struct{}
}

func New(db *pgxpool.Pool, encodedHash string) (*Auth, error) {
	h, err := parseHash(encodedHash)
	if err != nil {
		return nil, err
	}
	return &Auth{db: db, hash: h, checks: make(chan struct{}, 2)}, nil
}

// Login checks the password and returns a new session token for the cookie.
func (a *Auth) Login(ctx context.Context, password string) (string, error) {
	select {
	case a.checks <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	ok := a.hash.matches(password)
	<-a.checks
	if !ok {
		return "", ErrWrongPassword
	}

	token := rand.Text() + rand.Text() // about 260 random bits
	if _, err := a.db.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now()`); err != nil {
		return "", fmt.Errorf("clear old sessions: %w", err)
	}
	_, err := a.db.Exec(ctx, `INSERT INTO sessions (token_hash, expires_at) VALUES ($1, $2)`,
		a.digest(token), time.Now().Add(SessionLife))
	if err != nil {
		return "", fmt.Errorf("save session: %w", err)
	}
	return token, nil
}

// Valid reports whether the token belongs to a live session.
func (a *Auth) Valid(ctx context.Context, token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	var ok bool
	err := a.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM sessions WHERE token_hash = $1 AND expires_at > now())`,
		a.digest(token)).Scan(&ok)
	return ok, err
}

func (a *Auth) Logout(ctx context.Context, token string) error {
	_, err := a.db.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, a.digest(token))
	return err
}

// digest is what the database keeps instead of the token. Mixing in the password
// hash means that changing the password ends every session.
func (a *Auth) digest(token string) []byte {
	m := hmac.New(sha256.New, a.hash.key)
	m.Write([]byte(token))
	return m.Sum(nil)
}
