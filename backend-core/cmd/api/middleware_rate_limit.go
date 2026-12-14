package main

import (
	"container/list"
	"crypto/sha256"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// rateClass is one token bucket policy: burst requests at once, then one more
// every interval. Each class keeps its own buckets, so traffic in one class
// never uses up another.
type rateClass struct {
	name     string
	interval time.Duration
	burst    int
}

// refillTime is how long an unused bucket of the class takes to fill up
// again. After that long without a request a bucket is the same as a new
// one, so it can be dropped.
func (c rateClass) refillTime() time.Duration {
	return c.interval * time.Duration(c.burst)
}

// Auth rate-limit classes. Per-IP classes run as middleware in front of the
// handler; per-account classes run inside the handler, keyed by the typed
// email (trimmed, lowercased) whether or not an account has it.
var (
	// Login and first-login password change, per client IP: 5 at once, then
	// 12 a minute. Enough for typos; slows password spraying from one host.
	limitCredentialsIP = rateClass{name: "credentials-ip", interval: 5 * time.Second, burst: 5}
	// Login and first-login password change, per account, from any IP: 5 at
	// once, then 1 a minute (60 guesses an hour against one account, however
	// many IPs the attacker has). The cost: an attacker can keep a known
	// email at 429 for as long as they keep sending.
	limitCredentialsAccount = rateClass{name: "credentials-account", interval: time.Minute, burst: 5}
	// Forgot and reset password, per client IP: 5 at once, then 5 a minute.
	// Reset tokens are 256-bit, so this only caps mail and bcrypt work.
	limitRecoveryIP = rateClass{name: "recovery-ip", interval: 12 * time.Second, burst: 5}
	// Forgot password, per email: 3 mails at once, then 1 every 15 minutes.
	// Over the limit the response stays the same 200; no token, no mail.
	limitRecoveryAccount = rateClass{name: "recovery-account", interval: 15 * time.Minute, burst: 3}
	// Refresh and logout, per client IP: 30 at once, then 1 a second. The SPA
	// refreshes after any 401 and from every open tab, and several users can
	// share one office IP; a refresh token is 256-bit, so there is nothing
	// to guess.
	limitSessionIP = rateClass{name: "session-ip", interval: time.Second, burst: 30}
)

// limiterMaxKeysPerClass caps the buckets one class holds. One bucket costs
// about 300 bytes (key of at most 43 bytes, rate.Limiter, list element, map
// entry), so a full class is about 6 MB and all five classes about 30 MB,
// well inside the API's 512 MiB limit. Legitimate use is a few hundred users
// and offices; 20,000 distinct clients or emails in one class within its
// refill time (at most 45 minutes) only happens under a flood, for example
// from the 65,536 /64s of one IPv6 /48.
const limiterMaxKeysPerClass = 20000

// limiterShrinkMin is the map size below which a class never rebuilds its
// map; small maps are not worth copying.
const limiterShrinkMin = 1024

type limiterBucket struct {
	key      string
	limiter  *rate.Limiter
	lastUsed time.Time
}

// classBuckets holds the buckets of one rate class, in a map for lookup and
// in a list ordered from most to least recently used. Each class has its own
// lock, map, and cap, so a flood of one class cannot evict, reset, or slow
// down the buckets of another.
type classBuckets struct {
	mu    sync.Mutex
	class rateClass
	index map[string]*list.Element
	lru   *list.List // of *limiterBucket, front = most recently used
	// peak is the largest len(index) since the map was last built. Go maps
	// never give memory back, so when idle eviction leaves a quarter of the
	// peak or less, the map is replaced by a fresh one.
	peak int
}

func newClassBuckets(c rateClass) *classBuckets {
	return &classBuckets{class: c, index: make(map[string]*list.Element), lru: list.New()}
}

// allow takes one token from the bucket of key. The clock is read with the
// class lock held, so callers see times in lock order: lastUsed in the LRU
// and the times given to rate.Limiter.AllowN never go backwards.
func (cb *classBuckets) allow(clock func() time.Time, key string) bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	now := clock()

	cb.evictIdleLocked(now)
	if e, ok := cb.index[key]; ok {
		b := e.Value.(*limiterBucket)
		b.lastUsed = now
		cb.lru.MoveToFront(e)
		return b.limiter.AllowN(now, 1)
	}
	// At the cap, drop the least recently used bucket rather than refuse
	// everyone: a flood then only recycles buckets, the attacker's first.
	for cb.lru.Len() >= limiterMaxKeysPerClass {
		cb.removeLocked(cb.lru.Back())
	}
	b := &limiterBucket{key: key, limiter: rate.NewLimiter(rate.Every(cb.class.interval), cb.class.burst), lastUsed: now}
	cb.index[key] = cb.lru.PushFront(b)
	if n := len(cb.index); n > cb.peak {
		cb.peak = n
	}
	return b.limiter.AllowN(now, 1)
}

// evictIdleLocked drops buckets unused for the class refill time: they are
// full again, the same as a new bucket. The list is ordered by last use, so
// only the idle tail is visited.
func (cb *classBuckets) evictIdleLocked(now time.Time) {
	refill := cb.class.refillTime()
	for e := cb.lru.Back(); e != nil; e = cb.lru.Back() {
		if now.Sub(e.Value.(*limiterBucket).lastUsed) < refill {
			break
		}
		cb.removeLocked(e)
	}
	if cb.peak >= limiterShrinkMin && len(cb.index) <= cb.peak/4 {
		fresh := make(map[string]*list.Element, len(cb.index))
		for k, e := range cb.index {
			fresh[k] = e
		}
		cb.index, cb.peak = fresh, len(fresh)
	}
}

func (cb *classBuckets) removeLocked(e *list.Element) {
	delete(cb.index, e.Value.(*limiterBucket).key)
	cb.lru.Remove(e)
}

// authRateLimiter holds token buckets per class, keyed by client (IP or
// account digest). Idle buckets are dropped as their class is used, and no
// class holds more than limiterMaxKeysPerClass buckets.
type authRateLimiter struct {
	now func() time.Time

	mu      sync.Mutex // guards classes only; buckets have per-class locks
	classes map[string]*classBuckets
}

// newAuthRateLimiter returns a limiter that reads time from now (time.Now
// when nil).
func newAuthRateLimiter(now func() time.Time) *authRateLimiter {
	if now == nil {
		now = time.Now
	}
	return &authRateLimiter{now: now, classes: make(map[string]*classBuckets)}
}

func (l *authRateLimiter) class(c rateClass) *classBuckets {
	l.mu.Lock()
	defer l.mu.Unlock()
	cb, ok := l.classes[c.name]
	if !ok {
		cb = newClassBuckets(c)
		l.classes[c.name] = cb
	}
	return cb
}

// allow takes one token from the bucket of class c for key.
func (l *authRateLimiter) allow(c rateClass, key string) bool {
	return l.class(c).allow(l.now, key)
}

// trustedProxies are the networks whose X-Forwarded-For is believed
// (TRUSTED_PROXY_CIDRS). Empty means the peer address is always the client.
type trustedProxies []netip.Prefix

// parseTrustedProxies reads a comma-separated list of CIDRs. Blank items are
// skipped; anything else that is not a CIDR is an error.
func parseTrustedProxies(raw string) (trustedProxies, error) {
	var out trustedProxies
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		p, err := netip.ParsePrefix(item)
		if err != nil {
			return nil, fmt.Errorf("TRUSTED_PROXY_CIDRS: %q is not a CIDR: %w", item, err)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

func (p trustedProxies) contains(a netip.Addr) bool {
	a = a.Unmap()
	for _, prefix := range p {
		if prefix.Contains(a) {
			return true
		}
	}
	return false
}

// parseIPEntry parses an address as found in RemoteAddr or X-Forwarded-For:
// with or without a port, IPv4-mapped IPv6 unmapped, zone dropped.
func parseIPEntry(s string) (netip.Addr, bool) {
	s = strings.TrimSpace(s)
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap().WithZone(""), true
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap().WithZone(""), true
	}
	return netip.Addr{}, false
}

// clientAddr returns the client address of r. When the peer is not a trusted
// proxy, it is the client and X-Forwarded-For is ignored (anyone can send
// it). When the peer is trusted, X-Forwarded-For (every header line, comma
// separated) is read from the right: trusted entries are proxies and are
// skipped, and the first untrusted entry is the client. Everything to the
// left of it was written by the client and is never used. An entry that is
// not an IP stops the walk, and so does running out of entries; both fall
// back to the peer address. ok is false when RemoteAddr is not an IP.
func (p trustedProxies) clientAddr(r *http.Request) (netip.Addr, bool) {
	peer, ok := parseIPEntry(r.RemoteAddr)
	if !ok {
		return netip.Addr{}, false
	}
	if !p.contains(peer) {
		return peer, true
	}
	lines := r.Header.Values("X-Forwarded-For")
	for i := len(lines) - 1; i >= 0; i-- {
		entries := strings.Split(lines[i], ",")
		for j := len(entries) - 1; j >= 0; j-- {
			if strings.TrimSpace(entries[j]) == "" {
				continue
			}
			a, ok := parseIPEntry(entries[j])
			if !ok {
				return peer, true
			}
			if !p.contains(a) {
				return a, true
			}
		}
	}
	return peer, true
}

// clientIP is the client address of r as text for logs; RemoteAddr's host
// when it is not an IP.
func (p trustedProxies) clientIP(r *http.Request) string {
	if a, ok := p.clientAddr(r); ok {
		return a.String()
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// rateKey is the per-IP bucket key of r. IPv6 clients are keyed by their /64,
// the block a single host or site usually gets, so one host cannot mint new
// buckets by cycling addresses.
func (p trustedProxies) rateKey(r *http.Request) string {
	a, ok := p.clientAddr(r)
	if !ok {
		return p.clientIP(r)
	}
	if a.Is6() {
		prefix, err := a.Prefix(64)
		if err == nil {
			return prefix.String()
		}
	}
	return a.String()
}

// accountRateKeyBytes is the size of a per-account bucket key: a truncated
// SHA-256 of the normalized email. 128 bits make a collision between two
// real emails negligible, and every key costs the same memory however long
// the typed email is.
const accountRateKeyBytes = 16

// accountRateKey is the per-account bucket key for a typed email. ok is false
// for a value no account can have (see lookupEmail); such requests are only
// limited per IP.
func accountRateKey(rawEmail string) (string, bool) {
	email, ok := lookupEmail(rawEmail)
	if !ok {
		return "", false
	}
	sum := sha256.Sum256([]byte(strings.ToLower(email)))
	return string(sum[:accountRateKeyBytes]), true
}

const msgTooManyRequests = "Too many requests"

func (cfg *apiConfig) respondTooManyRequests(w http.ResponseWriter, r *http.Request) {
	cfg.respondWithError(w, r, http.StatusTooManyRequests, msgTooManyRequests, nil)
}

// middlewareAuthRateLimit limits next per client IP in class c.
func (cfg *apiConfig) middlewareAuthRateLimit(c rateClass, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if cfg.authLimiter != nil && !cfg.authLimiter.allow(c, cfg.trustedProxies.rateKey(r)) {
			cfg.respondTooManyRequests(w, r)
			return
		}
		next(w, r)
	}
}

// allowAccount takes one token from the class c bucket of the typed email. It
// runs before the user lookup, so a known and an unknown email are limited
// and answered alike.
func (cfg *apiConfig) allowAccount(c rateClass, rawEmail string) bool {
	if cfg.authLimiter == nil {
		return true
	}
	key, ok := accountRateKey(rawEmail)
	if !ok {
		return true
	}
	return cfg.authLimiter.allow(c, key)
}
