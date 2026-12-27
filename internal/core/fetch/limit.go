package fetch

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/time/rate"
)

// A Limit decides when the next request to a source may be sent.
type Limit interface {
	// Wait returns when it is the caller's turn. During a pause it returns
	// ErrRefused straight away, and if one starts while the caller waits, it
	// returns ErrRefused when the turn comes.
	Wait(context.Context) error
	// Pause stops requests for this long. It never shortens an earlier pause.
	Pause(context.Context, time.Duration) error
}

// longestWait is for callers with no deadline of their own.
const longestWait = time.Minute

type sharedLimit struct {
	db     *pgxpool.Pool
	source string
	every  time.Duration
}

// SharedLimit leaves a gap of every between requests to a source, counted across
// all programs that use the same database.
func SharedLimit(db *pgxpool.Pool, source string, every time.Duration) Limit {
	return &sharedLimit{db, source, every}
}

func (l *sharedLimit) Wait(ctx context.Context) error {
	longest := longestWait
	if end, ok := ctx.Deadline(); ok {
		longest = min(longest, time.Until(end))
	}
	// This books the next free moment. Updating one row makes callers take turns,
	// and only the database's clock is used, so theirs needn't agree. A caller that
	// can't wait long enough books nothing, or it would hold up the others.
	var wait time.Duration
	err := l.db.QueryRow(ctx, `
		INSERT INTO fetch_limits AS l (source, next_at) VALUES ($1, clock_timestamp() + $2::interval)
		ON CONFLICT (source) DO UPDATE SET next_at = greatest(l.next_at, clock_timestamp()) + $2::interval
		WHERE l.paused_until <= clock_timestamp() AND l.next_at <= clock_timestamp() + $3::interval
		RETURNING next_at - $2::interval - clock_timestamp()`, l.source, l.every, longest).Scan(&wait)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := l.checkPause(ctx); err != nil {
			return err
		}
		return errors.New("too many requests are already waiting for this source")
	}
	if err != nil {
		return fmt.Errorf("rate limit: %w", err)
	}
	if wait <= 0 {
		return nil
	}
	select {
	case <-time.After(wait):
		// The source may have refused someone else in the meantime.
		return l.checkPause(ctx)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *sharedLimit) checkPause(ctx context.Context) error {
	var paused bool
	err := l.db.QueryRow(ctx, `SELECT paused_until > clock_timestamp() FROM fetch_limits WHERE source = $1`,
		l.source).Scan(&paused)
	if err != nil {
		return fmt.Errorf("rate limit: %w", err)
	}
	if paused {
		return ErrRefused
	}
	return nil
}

func (l *sharedLimit) Pause(ctx context.Context, d time.Duration) error {
	_, err := l.db.Exec(ctx, `
		INSERT INTO fetch_limits AS l (source, next_at, paused_until)
		VALUES ($1, clock_timestamp(), clock_timestamp() + $2::interval)
		ON CONFLICT (source) DO UPDATE SET paused_until = greatest(l.paused_until, excluded.paused_until)`,
		l.source, d)
	if err != nil {
		return fmt.Errorf("save pause: %w", err)
	}
	return nil
}

type memoryLimit struct {
	turns *rate.Limiter

	mu          sync.Mutex
	pausedUntil time.Time
}

// MemoryLimit is for tests with a fake clock. The site must use SharedLimit,
// because a second program wouldn't know about this one.
func MemoryLimit(every time.Duration) Limit {
	return &memoryLimit{turns: rate.NewLimiter(rate.Every(every), 1)}
}

func (l *memoryLimit) Wait(ctx context.Context) error {
	if err := l.checkPause(); err != nil {
		return err
	}
	if err := l.turns.Wait(ctx); err != nil {
		return err
	}
	return l.checkPause()
}

func (l *memoryLimit) checkPause() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Now().Before(l.pausedUntil) {
		return ErrRefused
	}
	return nil
}

func (l *memoryLimit) Pause(_ context.Context, d time.Duration) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if until := time.Now().Add(d); until.After(l.pausedUntil) {
		l.pausedUntil = until
	}
	return nil
}
