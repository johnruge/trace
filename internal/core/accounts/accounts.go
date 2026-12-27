// Package accounts handles optional accounts. An account is one private key: it
// raises someone's limits and keeps the questions they asked. No name, email or
// password is ever stored.
package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	SessionLife = 30 * 24 * time.Hour
	// Questions are forgotten after this long, unless they are pinned.
	questionLife = 30 * 24 * time.Hour
	maxQuestions = 500 // for one account
)

var ErrWrongKey = errors.New("no account has this key")

type Account struct {
	ID            int64
	SaveQuestions bool
}

type Accounts struct{ DB *pgxpool.Pool }

// Create makes an account and returns its key, which can't be shown again.
func (a *Accounts) Create(ctx context.Context) (Account, string, error) {
	key := "trace_" + rand.Text() + rand.Text() // about 260 random bits
	acc := Account{SaveQuestions: true}
	err := a.DB.QueryRow(ctx, `INSERT INTO accounts (key_hash) VALUES ($1) RETURNING id`, digest(key)).Scan(&acc.ID)
	if err != nil {
		return Account{}, "", fmt.Errorf("save account: %w", err)
	}
	return acc, key, nil
}

// digest is what the database keeps instead of a key or a cookie, so a leaked
// table can't be used to log in. A slow password hash isn't needed, because these
// are random and far too long to guess.
func digest(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

func (a *Accounts) ByKey(ctx context.Context, key string) (Account, error) {
	return a.one(ctx, `SELECT id, save_questions FROM accounts WHERE key_hash = $1`, digest(strings.TrimSpace(key)))
}

// BySession finds who a browser's cookie belongs to.
func (a *Accounts) BySession(ctx context.Context, token string) (Account, error) {
	return a.one(ctx, `SELECT a.id, a.save_questions FROM sessions s JOIN accounts a ON a.id = s.account_id
		WHERE s.token_hash = $1 AND s.expires_at > now()`, digest(token))
}

func (a *Accounts) one(ctx context.Context, query string, hash []byte) (acc Account, err error) {
	err = a.DB.QueryRow(ctx, query, hash).Scan(&acc.ID, &acc.SaveQuestions)
	if errors.Is(err, pgx.ErrNoRows) {
		return acc, ErrWrongKey
	}
	if err != nil {
		return acc, fmt.Errorf("find account: %w", err)
	}
	return acc, nil
}

// Login returns a new token for a browser's cookie, so the key itself needn't stay
// in the browser and logging out really ends it.
func (a *Accounts) Login(ctx context.Context, id int64) (string, error) {
	token := rand.Text() + rand.Text()
	if _, err := a.DB.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now()`); err != nil {
		return "", fmt.Errorf("clear old sessions: %w", err)
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO sessions (token_hash, expires_at, account_id) VALUES ($1, $2, $3)`,
		digest(token), time.Now().Add(SessionLife), id)
	if err != nil {
		return "", fmt.Errorf("save session: %w", err)
	}
	return token, nil
}

func (a *Accounts) Logout(ctx context.Context, token string) error {
	return a.exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, digest(token))
}

// Delete removes an account with its logins and questions.
func (a *Accounts) Delete(ctx context.Context, id int64) error {
	return a.exec(ctx, `DELETE FROM accounts WHERE id = $1`, id)
}

func (a *Accounts) SetSaving(ctx context.Context, id int64, on bool) error {
	return a.exec(ctx, `UPDATE accounts SET save_questions = $2 WHERE id = $1`, id, on)
}

type Question struct {
	ID      int64     `json:"id"`
	Q       string    `json:"q"`
	AskedAt time.Time `json:"askedAt"`
	Pinned  bool      `json:"pinned"`
}

// Remember saves a question, or moves it to the top if it was asked before.
func (a *Accounts) Remember(ctx context.Context, id int64, question string) error {
	err := a.exec(ctx, `INSERT INTO questions (account_id, question) VALUES ($1, $2)
		ON CONFLICT (account_id, question) DO UPDATE SET asked_at = now()`, id, question)
	if err != nil {
		return err
	}
	return a.exec(ctx, `DELETE FROM questions WHERE account_id = $1 AND id IN
		(SELECT id FROM questions WHERE account_id = $1 ORDER BY pinned DESC, asked_at DESC OFFSET $2)`, id, maxQuestions)
}

func (a *Accounts) Questions(ctx context.Context, id int64) ([]Question, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, question, asked_at, pinned FROM questions
		WHERE account_id = $1 AND (pinned OR asked_at > $2) ORDER BY pinned DESC, asked_at DESC`, id, time.Now().Add(-questionLife))
	if err != nil {
		return nil, fmt.Errorf("list questions: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Question])
	if err != nil {
		return nil, fmt.Errorf("list questions: %w", err)
	}
	return out, nil
}

// These take the account too, so nobody can touch another account's questions.

func (a *Accounts) Pin(ctx context.Context, id, question int64, pinned bool) error {
	return a.exec(ctx, `UPDATE questions SET pinned = $3 WHERE account_id = $1 AND id = $2`, id, question, pinned)
}

func (a *Accounts) Forget(ctx context.Context, id, question int64) error {
	return a.exec(ctx, `DELETE FROM questions WHERE account_id = $1 AND id = $2`, id, question)
}

func (a *Accounts) ForgetAll(ctx context.Context, id int64) error {
	return a.exec(ctx, `DELETE FROM questions WHERE account_id = $1`, id)
}

func (a *Accounts) exec(ctx context.Context, query string, args ...any) error {
	if _, err := a.DB.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("change account: %w", err)
	}
	return nil
}

// CleanUp deletes old questions once a day until ctx ends.
func (a *Accounts) CleanUp(ctx context.Context, failed func(error)) {
	for {
		if err := a.exec(ctx, `DELETE FROM questions WHERE NOT pinned AND asked_at < $1`, time.Now().Add(-questionLife)); err != nil && ctx.Err() == nil {
			failed(err)
		}
		select {
		case <-time.After(24 * time.Hour):
		case <-ctx.Done():
			return
		}
	}
}
