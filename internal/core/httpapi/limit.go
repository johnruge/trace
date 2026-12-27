package httpapi

import (
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const maxTracked = 10_000

// Limiter gives each visitor their own allowance, which refills steadily.
type Limiter struct {
	mu    sync.Mutex
	seen  map[string]*visitor
	every rate.Limit
	burst int
	per   time.Duration
}

type visitor struct {
	limiter *rate.Limiter
	last    time.Time
}

// NewLimiter allows n at once, and n more over each period.
func NewLimiter(n int, per time.Duration) *Limiter {
	return &Limiter{seen: map[string]*visitor{}, every: rate.Every(per / time.Duration(n)), burst: n, per: per}
}

func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	v := l.seen[key]
	if v == nil {
		if len(l.seen) >= maxTracked {
			l.makeRoom(now)
		}
		v = &visitor{limiter: rate.NewLimiter(l.every, l.burst)}
		l.seen[key] = v
	}
	v.last = now
	return v.limiter.Allow()
}

// makeRoom forgets visitors who have been idle long enough to have a full
// allowance anyway. If there are none, it forgets the one idle the longest:
// refusing newcomers would let one person with many addresses lock everybody out.
func (l *Limiter) makeRoom(now time.Time) {
	oldest, last := "", now
	for k, v := range l.seen {
		if now.Sub(v.last) > l.per {
			delete(l.seen, k)
		} else if !v.last.After(last) {
			oldest, last = k, v.last
		}
	}
	if len(l.seen) >= maxTracked {
		delete(l.seen, oldest)
	}
}

func (l *Limiter) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.Allow(clientKey(r)) {
			SlowDown(w, l.per)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// SlowDown is the reply to someone who has used up their allowance.
func SlowDown(w http.ResponseWriter, per time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(min(per, time.Hour).Seconds())))
	message := "Too many requests. Wait a minute and try again."
	if per > time.Hour {
		message = "Too many tries. Try again tomorrow."
	}
	Error(w, http.StatusTooManyRequests, "slow_down", message)
}

// clientKey identifies the visitor. Only Caddy can reach this server, and Caddy
// writes the real address last, so earlier entries (which a visitor could
// forge) are ignored.
func clientKey(r *http.Request) string {
	raw, _, _ := net.SplitHostPort(r.RemoteAddr)
	if f := r.Header.Get("X-Forwarded-For"); f != "" {
		raw = strings.TrimSpace(f[strings.LastIndex(f, ",")+1:])
	}
	ip, err := netip.ParseAddr(raw)
	if err != nil {
		return "unknown"
	}
	if ip = ip.Unmap(); ip.Is6() {
		// One home usually owns a whole /64, so count it as one visitor.
		p, _ := ip.WithZone("").Prefix(64)
		return p.String()
	}
	return ip.String()
}
