package fetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func client(rt roundTrip) *Client {
	return New(Options{
		Hosts: []string{"good.example"}, UserAgent: "Trace test", Limit: MemoryLimit(220 * time.Millisecond),
		MaxBytes: 100, Timeout: 30 * time.Second, Cooldown: time.Minute, Transport: rt,
	})
}

// synctest runs with a fake clock, so these tests are exact and instant.

func TestRateIsSharedByAllCallers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var times []time.Time
		c := client(func(*http.Request) (*http.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			times = append(times, time.Now())
			return reply(200, "ok"), nil
		})
		var wg sync.WaitGroup
		for range 40 {
			wg.Go(func() {
				if _, _, err := c.Get(t.Context(), "https://good.example/"); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if len(times) != 40 {
			t.Fatalf("got %d requests, want 40", len(times))
		}
		for i := 5; i < len(times); i++ {
			if gap := times[i].Sub(times[i-5]); gap <= time.Second {
				t.Fatalf("6 requests within %v", gap)
			}
		}
	})
}

func TestRefusalPausesEveryone(t *testing.T) {
	for _, status := range []int{403, 429} {
		synctest.Test(t, func(t *testing.T) {
			calls := 0
			c := client(func(*http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					return reply(status, ""), nil
				}
				return reply(200, "ok"), nil
			})
			start := time.Now()
			for range 3 {
				if _, _, err := c.Get(t.Context(), "https://good.example/"); !errors.Is(err, ErrRefused) {
					t.Fatalf("got %v, want ErrRefused", err)
				}
			}
			if took := time.Since(start); took > time.Second {
				t.Fatalf("took %v to refuse; retrying is pointless", took)
			}
			if calls != 1 {
				t.Fatalf("sent %d requests while refused, want 1", calls)
			}
			time.Sleep(61 * time.Second)
			if _, _, err := c.Get(t.Context(), "https://good.example/"); err != nil {
				t.Fatalf("after the pause: %v", err)
			}
		})
	}
}

func TestServerErrorsAreRetriedThenReported(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		c := client(func(*http.Request) (*http.Response, error) { calls++; return reply(503, ""), nil })
		if _, _, err := c.Get(t.Context(), "https://good.example/"); err == nil {
			t.Fatal("want an error")
		}
		if calls != attempts {
			t.Fatalf("got %d attempts, want %d", calls, attempts)
		}
	})
}

func TestSlowSourceTimesOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := client(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })
		start := time.Now()
		if _, _, err := c.Get(t.Context(), "https://good.example/"); err == nil {
			t.Fatal("want an error")
		}
		if took := time.Since(start); took > 2*time.Minute {
			t.Fatalf("gave up after %v", took)
		}
	})
}

func TestCancelStopsWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := client(func(*http.Request) (*http.Response, error) { return reply(503, ""), nil })
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		start := time.Now()
		if _, _, err := c.Get(ctx, "https://good.example/"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v", err)
		}
		if took := time.Since(start); took > 100*time.Millisecond {
			t.Fatalf("took %v to stop", took)
		}
	})
}

func TestSizeLimit(t *testing.T) {
	c := client(func(*http.Request) (*http.Response, error) { return reply(200, strings.Repeat("x", 101)), nil })
	if _, _, err := c.Get(t.Context(), "https://good.example/"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v, want ErrTooLarge", err)
	}
}

func TestOnlyAllowedAddresses(t *testing.T) {
	c := client(func(*http.Request) (*http.Response, error) { t.Error("request was sent"); return reply(200, ""), nil })
	for _, u := range []string{
		"http://good.example/", "https://evil.example/", "https://good.example.evil.example/",
		"https://good.example:8443/", "https://user@good.example/", "https://127.0.0.1/", "file:///etc/passwd",
	} {
		if _, _, err := c.Get(t.Context(), u); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: got %v, want ErrBlocked", u, err)
		}
	}
}

func TestRedirectToAnotherHostIsBlocked(t *testing.T) {
	c := client(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "good.example" {
			t.Errorf("followed redirect to %s", r.URL.Host)
		}
		res := reply(302, "")
		res.Header.Set("Location", "https://evil.example/")
		return res, nil
	})
	if _, _, err := c.Get(t.Context(), "https://good.example/"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("got %v, want ErrBlocked", err)
	}
}

func TestAllowedNameOnPrivateNetworkIsBlocked(t *testing.T) {
	c := New(Options{Hosts: []string{"localhost"}, Limit: MemoryLimit(time.Millisecond), MaxBytes: 1, Timeout: 5 * time.Second})
	if _, _, err := c.Get(t.Context(), "https://localhost/"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("got %v, want ErrBlocked", err)
	}
}

func TestIsPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true,
		"127.0.0.1": false, "10.0.0.1": false, "172.16.0.1": false, "192.168.1.1": false,
		"169.254.169.254": false, "100.100.1.1": false, "0.0.0.0": false, "::1": false,
		"fd00::1": false, "fe80::1": false, "::ffff:10.0.0.1": false, "64:ff9b::a00:1": false, "224.0.0.1": false,
	} {
		if got := isPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("isPublic(%s) = %v", addr, got)
		}
	}
}
