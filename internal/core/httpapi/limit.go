package httpapi

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const maxTracked = 10_000

// ipLimiter gives each visitor their own allowance.
type ipLimiter struct {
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

func newIPLimiter(n int, per time.Duration) *ipLimiter {
	return &ipLimiter{seen: map[string]*visitor{}, every: rate.Every(per / time.Duration(n)), burst: n, per: per}
}

func (l *ipLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	v := l.seen[key]
	if v == nil {
		if len(l.seen) >= maxTracked {
			for k, old := range l.seen {
				if now.Sub(old.last) > l.per { // idle this long means a full allowance anyway
					delete(l.seen, k)
				}
			}
			if len(l.seen) >= maxTracked {
				return false
			}
		}
		v = &visitor{limiter: rate.NewLimiter(l.every, l.burst)}
		l.seen[key] = v
	}
	v.last = now
	return v.limiter.Allow()
}

func (l *ipLimiter) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.allow(clientKey(r)) {
			w.Header().Set("Retry-After", "60")
			Error(w, http.StatusTooManyRequests, "slow_down", "Too many tries. Wait a minute and try again.")
			return
		}
		next.ServeHTTP(w, r)
	})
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
