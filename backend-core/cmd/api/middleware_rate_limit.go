package main

import (
	"net"
	"net/http"
	"sync"

	"golang.org/x/time/rate"
)

const (
	authRatePerSecond = 0.2 // ~12 requests / minute
	authRateBurst     = 5
)

type authRateLimiter struct {
	mu       sync.Mutex
	limiters map[string]*rate.Limiter
	r        rate.Limit
	burst    int
}

func newAuthRateLimiter() *authRateLimiter {
	return &authRateLimiter{
		limiters: make(map[string]*rate.Limiter),
		r:        rate.Limit(authRatePerSecond),
		burst:    authRateBurst,
	}
}

func (l *authRateLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	lim, ok := l.limiters[key]
	if !ok {
		lim = rate.NewLimiter(l.r, l.burst)
		l.limiters[key] = lim
	}
	return lim.Allow()
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (cfg *apiConfig) middlewareAuthRateLimit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limiter := cfg.authLimiter
		if limiter == nil {
			next(w, r)
			return
		}
		if !limiter.allow(clientIP(r)) {
			cfg.respondWithError(w, r, http.StatusTooManyRequests, "Too many requests", nil)
			return
		}
		next(w, r)
	}
}
