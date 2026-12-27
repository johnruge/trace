package fetch

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnruge/trace/internal/store/storetest"
)

// These use a real database, so the times are real too. They run one at a time
// and with few callers, because all tests together may open only 20 connections.

func nextAt(t *testing.T, db *pgxpool.Pool) (at time.Time) {
	t.Helper()
	if err := db.QueryRow(t.Context(), `SELECT next_at FROM fetch_limits WHERE source = 'a'`).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func TestProgramsShareOneRate(t *testing.T) {
	db := storetest.New(t)
	const every, each = 250 * time.Millisecond, 2
	start := time.Now()
	var wg sync.WaitGroup
	for range 2 { // each program has its own Limit
		l := SharedLimit(db, "a", every)
		for range each {
			wg.Go(func() {
				if err := l.Wait(t.Context()); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	// The first goes at once, so 4 requests have 3 gaps. The two clocks may differ a little.
	if took, want := time.Since(start), (2*each-1)*every; took < want-10*time.Millisecond || took > want+3*time.Second {
		t.Fatalf("4 requests took %v, want about %v", took, want)
	}
}

func TestQuietTimeIsNotSavedUp(t *testing.T) {
	l := SharedLimit(storetest.New(t), "a", 200*time.Millisecond)
	if err := l.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	start := time.Now()
	for range 3 {
		if err := l.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(start); took < 390*time.Millisecond {
		t.Fatalf("3 requests after a quiet second took %v, want 400ms", took)
	}
}

func TestPauseIsSharedAndNeverShortened(t *testing.T) {
	db := storetest.New(t)
	one, two := SharedLimit(db, "a", time.Millisecond), SharedLimit(db, "a", time.Millisecond)
	if err := one.Pause(t.Context(), 500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := two.Wait(t.Context()); !errors.Is(err, ErrRefused) {
		t.Fatalf("got %v, want ErrRefused", err)
	}
	if err := SharedLimit(db, "b", time.Millisecond).Wait(t.Context()); err != nil {
		t.Fatalf("another source: %v", err)
	}
	time.Sleep(600 * time.Millisecond)
	if err := two.Wait(t.Context()); err != nil {
		t.Fatalf("after the pause: %v", err)
	}

	for _, d := range []time.Duration{time.Hour, time.Millisecond} {
		if err := one.Pause(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(10 * time.Millisecond)
	if err := two.Wait(t.Context()); !errors.Is(err, ErrRefused) {
		t.Fatalf("a short pause ended a long one: %v", err)
	}
}

func TestPauseStopsCallersAlreadyWaiting(t *testing.T) {
	db := storetest.New(t)
	for name, l := range map[string]Limit{
		"shared": SharedLimit(db, "a", 2*time.Second),
		"memory": MemoryLimit(2 * time.Second),
	} {
		t.Run(name, func(t *testing.T) {
			if err := l.Wait(t.Context()); err != nil {
				t.Fatal(err)
			}
			waiting := make(chan error, 1)
			go func() { waiting <- l.Wait(t.Context()) }()
			time.Sleep(500 * time.Millisecond) // it has booked its turn by now
			if err := l.Pause(t.Context(), time.Minute); err != nil {
				t.Fatal(err)
			}
			if err := <-waiting; !errors.Is(err, ErrRefused) {
				t.Fatalf("got %v, want ErrRefused", err)
			}
		})
	}
}

func TestNoTurnIsBookedThatCannotBeUsed(t *testing.T) {
	db := storetest.New(t)
	l := SharedLimit(db, "a", 30*time.Second)
	if err := l.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	before := nextAt(t, db)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	start := time.Now()
	if err := l.Wait(ctx); err == nil || errors.Is(err, ErrRefused) {
		t.Fatalf("got %v, want an error about waiting", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("took %v to say so", took)
	}
	if after := nextAt(t, db); !after.Equal(before) {
		t.Fatalf("the next turn moved from %v to %v", before, after)
	}
}

func TestCancelEndsAWaitForATurn(t *testing.T) {
	l := SharedLimit(storetest.New(t), "a", 30*time.Second)
	if err := l.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(200*time.Millisecond, cancel)
	start := time.Now()
	if err := l.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("took %v to stop", took)
	}
}

func TestRefusalStopsOtherPrograms(t *testing.T) {
	db := storetest.New(t)
	program := func(rt roundTrip) *Client {
		return New(Options{Hosts: []string{"good.example"}, Limit: SharedLimit(db, "a", time.Millisecond),
			MaxBytes: 100, Timeout: 30 * time.Second, Cooldown: time.Minute, Transport: rt})
	}
	// The person gives up just as the refusal arrives. It must still be saved.
	ctx, cancel := context.WithCancel(t.Context())
	_, _, err := program(func(*http.Request) (*http.Response, error) {
		cancel()
		return reply(403, ""), nil
	}).Get(ctx, "https://good.example/")
	if err == nil {
		t.Fatal("want an error")
	}
	_, _, err = program(func(*http.Request) (*http.Response, error) {
		t.Error("another program sent a request during the pause")
		return reply(200, "ok"), nil
	}).Get(t.Context(), "https://good.example/")
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("got %v, want ErrRefused", err)
	}
}
