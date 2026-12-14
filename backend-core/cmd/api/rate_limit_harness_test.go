package main

import (
	"net/http"
	"testing"
	"time"
)

// limitHarness enables the auth rate limits on cfg with a fake clock and the
// given trusted proxies, and serves requests through the real router. The
// clock stands still unless advance is called, so bucket counts do not
// depend on how fast the test runs.
type limitHarness struct {
	t   *testing.T
	cfg *apiConfig
	h   http.Handler
	now time.Time
}

func newLimitHarness(t *testing.T, cfg *apiConfig, trustedCIDRs string) *limitHarness {
	t.Helper()
	proxies, err := parseTrustedProxies(trustedCIDRs)
	if err != nil {
		t.Fatal(err)
	}
	h := &limitHarness{t: t, cfg: cfg, now: time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)}
	cfg.authLimiter = newAuthRateLimiter(func() time.Time { return h.now })
	cfg.trustedProxies = proxies
	t.Cleanup(func() { cfg.authLimiter, cfg.trustedProxies = nil, nil })
	h.h = cfg.SetupRouter()
	return h
}

func (h *limitHarness) advance(d time.Duration) { h.now = h.now.Add(d) }

func (h *limitHarness) keys() int { return h.cfg.authLimiter.size() }
