// Package fetch downloads evidence from the internet safely. A Client reaches
// only the hosts it was given, never a private network, and never faster than
// its rate limit.
package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"syscall"
	"time"
)

var (
	ErrBlocked  = errors.New("address is not allowed")
	ErrTooLarge = errors.New("download is too large")
	ErrRefused  = errors.New("the source is refusing requests; waiting before trying again")
	ErrNotFound = errors.New("not found at the source")
)

type Options struct {
	Hosts     []string // exact host names allowed
	UserAgent string   // sent with every request
	Limit     Limit    // when each request may be sent
	MaxBytes  int64
	Timeout   time.Duration // for one attempt
	Cooldown  time.Duration // pause after a 403 or 429

	// Transport replaces the network in tests. Leave nil in production.
	Transport http.RoundTripper
}

type Client struct {
	opt  Options
	http *http.Client
}

func New(opt Options) *Client {
	base := opt.Transport
	if base == nil {
		base = publicOnlyTransport()
	}
	c := &Client{opt: opt}
	c.http = &http.Client{
		// The guard sits below redirects, so every hop is checked and counted.
		Transport: &guard{opt: opt, next: base},
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
	return c
}

const attempts = 3

// Get downloads one address. Server errors and dropped connections are retried
// with growing pauses. A refusal pauses everyone who shares the limit, because
// continuing to knock is what gets an address banned.
func (c *Client) Get(ctx context.Context, address string) ([]byte, string, error) {
	var err error
	for i := range attempts {
		if i > 0 {
			select {
			case <-time.After(time.Duration(1<<(i-1)) * time.Second):
			case <-ctx.Done():
				return nil, "", ctx.Err()
			}
		}
		var body []byte
		var kind string
		var again bool
		body, kind, again, err = c.once(ctx, address)
		if err == nil {
			return body, kind, nil
		}
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		if !again {
			return nil, "", err
		}
	}
	return nil, "", err
}

func (c *Client) once(ctx context.Context, address string) (body []byte, kind string, again bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, c.opt.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, "", false, fmt.Errorf("build request: %w", err)
	}
	res, err := c.http.Do(req)
	if err != nil {
		final := errors.Is(err, ErrBlocked) || errors.Is(err, ErrRefused) || errors.Is(err, ErrBudget)
		return nil, "", !final, fmt.Errorf("fetch: %w", err)
	}
	defer res.Body.Close()

	switch {
	case res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests:
		if err := c.pause(ctx, res.Header.Get("Retry-After")); err != nil {
			return nil, "", false, fmt.Errorf("%w: %w", ErrRefused, err)
		}
		return nil, "", false, ErrRefused
	case res.StatusCode == http.StatusNotFound:
		return nil, "", false, ErrNotFound
	case res.StatusCode >= 500:
		return nil, "", true, fmt.Errorf("the source returned status %d", res.StatusCode)
	case res.StatusCode != http.StatusOK:
		return nil, "", false, fmt.Errorf("the source returned status %d", res.StatusCode)
	}
	// Read one byte past the limit to tell "exactly full" from "too big".
	body, err = io.ReadAll(io.LimitReader(res.Body, c.opt.MaxBytes+1))
	if err != nil {
		return nil, "", true, fmt.Errorf("read download: %w", err)
	}
	if int64(len(body)) > c.opt.MaxBytes {
		return nil, "", false, ErrTooLarge
	}
	if b := budget(ctx); b != nil {
		if err := b.Received(ctx, int64(len(body))); err != nil {
			return nil, "", false, err
		}
	}
	return body, res.Header.Get("Content-Type"), false, nil
}

func (c *Client) pause(ctx context.Context, retryAfter string) error {
	wait := c.opt.Cooldown
	if s, err := strconv.Atoi(retryAfter); err == nil {
		wait = min(max(wait, time.Duration(s)*time.Second), time.Hour)
	}
	// The refusal counts for everyone, even if this caller has just given up.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return c.opt.Limit.Pause(ctx, wait)
}

// guard checks the address, waits its turn, and adds our identity.
type guard struct {
	opt  Options
	next http.RoundTripper
}

func (g *guard) RoundTrip(req *http.Request) (*http.Response, error) {
	if !allowed(req.URL, g.opt.Hosts) {
		return nil, ErrBlocked
	}
	// Waiting comes first: during a pause nothing is sent, so nothing is spent.
	if err := g.opt.Limit.Wait(req.Context()); err != nil {
		return nil, err
	}
	if b := budget(req.Context()); b != nil {
		if err := b.Spend(req.Context()); err != nil {
			return nil, err
		}
	}
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", g.opt.UserAgent)
	return g.next.RoundTrip(req)
}

func allowed(u *url.URL, hosts []string) bool {
	return u.Scheme == "https" && u.User == nil &&
		(u.Port() == "" || u.Port() == "443") && slices.Contains(hosts, u.Hostname())
}

func publicOnlyTransport() *http.Transport {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: publicOnly}
	return &http.Transport{
		Proxy:                 nil, // a proxy would hide the real destination from the check
		DialContext:           d.DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxConnsPerHost:       4,
	}
}

// publicOnly runs after DNS, on the address actually being dialled. Checking
// the name earlier would miss a public name that points at a private machine.
func publicOnly(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !isPublic(ap.Addr()) {
		return ErrBlocked
	}
	return nil
}

var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT, also Tailscale
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), // can wrap a private IPv4 address
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2002::/16"),
}

func isPublic(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range reserved {
		if p.Contains(a) {
			return false
		}
	}
	return true
}
