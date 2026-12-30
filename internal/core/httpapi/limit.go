package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"golang.org/x/time/rate"
)

// Limiter allows a number of requests, which refills steadily. One person and their
// agents use this server, so everyone shares it: it is there to stop a program that
// is stuck in a loop.
type Limiter struct {
	left *rate.Limiter
	per  time.Duration
}

// NewLimiter allows n at once, and n more over each period.
func NewLimiter(n int, per time.Duration) *Limiter {
	return &Limiter{left: rate.NewLimiter(rate.Every(per/time.Duration(n)), n), per: per}
}

func (l *Limiter) Allow() bool { return l.left.Allow() }

func (l *Limiter) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.Allow() {
			SlowDown(w, l.per)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// SlowDown is the reply when an allowance is used up.
func SlowDown(w http.ResponseWriter, per time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(per.Seconds())))
	Error(w, http.StatusTooManyRequests, "slow_down", "Too many requests. Wait a minute and try again.")
}
