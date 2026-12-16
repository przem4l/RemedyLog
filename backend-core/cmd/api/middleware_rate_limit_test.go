package main

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMiddlewareAuthRateLimit(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	cfg := &apiConfig{authLimiter: newAuthRateLimiter(func() time.Time { return now })}
	called := 0
	handler := cfg.middlewareAuthRateLimit(limitCredentialsIP, func(w http.ResponseWriter, r *http.Request) {
		called++
		w.WriteHeader(http.StatusOK)
	})
	send := func() int {
		req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
		req.RemoteAddr = "203.0.113.10:12345"
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec.Code
	}

	for i := 0; i < limitCredentialsIP.burst; i++ {
		if code := send(); code != http.StatusOK {
			t.Fatalf("request %d within burst: status = %d", i, code)
		}
	}
	if code := send(); code != http.StatusTooManyRequests {
		t.Fatalf("request over burst: status = %d, want 429", code)
	}
	now = now.Add(limitCredentialsIP.interval)
	if code := send(); code != http.StatusOK {
		t.Fatalf("after one interval: status = %d, want 200", code)
	}
	if code := send(); code != http.StatusTooManyRequests {
		t.Fatalf("second request after one interval: status = %d, want 429", code)
	}
	if called != limitCredentialsIP.burst+1 {
		t.Fatalf("handler called %d times, want %d", called, limitCredentialsIP.burst+1)
	}
}

func TestParseTrustedProxies(t *testing.T) {
	t.Parallel()

	got, err := parseTrustedProxies(" 10.244.0.0/16, ,fd00::/8,192.168.1.7/24 ")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"10.244.0.0/16", "fd00::/8", "192.168.1.0/24"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i].String() != want[i] {
			t.Errorf("prefix %d = %s, want %s", i, got[i], want[i])
		}
	}
	if got, err := parseTrustedProxies(""); err != nil || len(got) != 0 {
		t.Errorf("empty: got %v, %v; want none", got, err)
	}
	for _, bad := range []string{"10.244.0.0", "10.244.0.0/33", "envoy", "10.0.0.0/8,nope"} {
		if _, err := parseTrustedProxies(bad); err == nil {
			t.Errorf("parseTrustedProxies(%q) accepted a bad value", bad)
		}
	}
}

func TestClientAddr(t *testing.T) {
	t.Parallel()

	proxies, err := parseTrustedProxies("10.244.0.0/16,fd00::/8")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		proxies trustedProxies
		remote  string
		xff     []string
		want    string
	}{
		{"no trusted proxies: XFF ignored", nil, "203.0.113.9:5000", []string{"198.51.100.7"}, "203.0.113.9"},
		{"untrusted peer: XFF ignored", proxies, "203.0.113.9:5000", []string{"198.51.100.7"}, "203.0.113.9"},
		{"trusted peer, one entry", proxies, "10.244.1.5:5000", []string{"198.51.100.7"}, "198.51.100.7"},
		{"spoofed leftmost entry is not used", proxies, "10.244.1.5:5000", []string{"1.2.3.4, 198.51.100.7"}, "198.51.100.7"},
		{"trusted hops on the right are skipped", proxies, "10.244.1.5:5000", []string{"1.2.3.4, 198.51.100.7, 10.244.9.9"}, "198.51.100.7"},
		{"several header lines read right to left", proxies, "10.244.1.5:5000", []string{"1.2.3.4", "198.51.100.7", "10.244.9.9"}, "198.51.100.7"},
		{"only trusted entries: the peer", proxies, "10.244.1.5:5000", []string{"10.244.2.2, 10.244.3.3"}, "10.244.1.5"},
		{"no header: the peer", proxies, "10.244.1.5:5000", nil, "10.244.1.5"},
		{"garbage on the right stops the walk", proxies, "10.244.1.5:5000", []string{"198.51.100.7, unknown"}, "10.244.1.5"},
		{"entry with a port", proxies, "10.244.1.5:5000", []string{"198.51.100.7:4711"}, "198.51.100.7"},
		{"IPv6 peer and entry", proxies, "[fd00::1]:5000", []string{"2001:db8::7"}, "2001:db8::7"},
		{"IPv4-mapped peer is matched as IPv4", proxies, "[::ffff:10.244.1.5]:5000", []string{"198.51.100.7"}, "198.51.100.7"},
		{"empty entries are skipped", proxies, "10.244.1.5:5000", []string{"198.51.100.7, ,", " "}, "198.51.100.7"},
		{"peer without a port", nil, "203.0.113.9", nil, "203.0.113.9"},
		{"non-IP peer host: the host", proxies, "unix-socket:0", []string{"198.51.100.7"}, "unix-socket"},
		{"non-IP peer without a port: RemoteAddr as is", proxies, "@", []string{"198.51.100.7"}, "@"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remote
			for _, v := range tc.xff {
				req.Header.Add("X-Forwarded-For", v)
			}
			if got := tc.proxies.clientIP(req); got != tc.want {
				t.Fatalf("clientIP = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestRateKeyGroupsIPv6By64(t *testing.T) {
	t.Parallel()

	key := func(remote string) string {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = remote
		return trustedProxies(nil).rateKey(req)
	}
	if a, b := key("[2001:db8:1:2::1]:1"), key("[2001:db8:1:2:aaaa::9]:2"); a != b || a != "2001:db8:1:2::/64" {
		t.Errorf("same /64: keys %q and %q, want both 2001:db8:1:2::/64", a, b)
	}
	if a, b := key("[2001:db8:1:2::1]:1"), key("[2001:db8:1:3::1]:1"); a == b {
		t.Errorf("different /64 share key %q", a)
	}
	if got := key("198.51.100.7:1"); got != "198.51.100.7" {
		t.Errorf("IPv4 key = %q", got)
	}
	// A peer that is not an IP is keyed by its clientIP text.
	if got := key("unix-socket:0"); got != "unix-socket" {
		t.Errorf("non-IP key = %q, want unix-socket", got)
	}
}

// classLen is the number of buckets class c holds.
func (l *authRateLimiter) classLen(c rateClass) int {
	cb := l.class(c)
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return len(cb.index)
}

// has reports whether class c holds a bucket for key.
func (l *authRateLimiter) has(c rateClass, key string) bool {
	cb := l.class(c)
	cb.mu.Lock()
	defer cb.mu.Unlock()
	_, ok := cb.index[key]
	return ok
}

// size is the number of buckets in all classes.
func (l *authRateLimiter) size() int {
	l.mu.Lock()
	classes := make([]*classBuckets, 0, len(l.classes))
	for _, cb := range l.classes {
		classes = append(classes, cb)
	}
	l.mu.Unlock()
	n := 0
	for _, cb := range classes {
		cb.mu.Lock()
		n += len(cb.index)
		cb.mu.Unlock()
	}
	return n
}

func TestAuthRateLimiterEvictsIdleBuckets(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	l := newAuthRateLimiter(func() time.Time { return now })
	for i := 0; i < limitCredentialsIP.burst; i++ {
		l.allow(limitCredentialsIP, "a")
	}
	l.allow(limitRecoveryAccount, "b")
	if n := l.size(); n != 2 {
		t.Fatalf("buckets = %d, want 2", n)
	}

	// Just short of the credentials refill time: nothing goes, and "a" is
	// still limited.
	now = now.Add(limitCredentialsIP.refillTime() - time.Second)
	l.allow(limitCredentialsIP, "c")
	if !l.has(limitCredentialsIP, "a") || l.classLen(limitCredentialsIP) != 2 {
		t.Fatalf("credentials buckets before refill time = %d, want 2 with a", l.classLen(limitCredentialsIP))
	}

	// Past the credentials refill time but within the recovery one: only
	// the idle credentials bucket goes, and it comes back full.
	now = now.Add(2 * time.Second)
	l.allow(limitCredentialsIP, "c")
	if l.has(limitCredentialsIP, "a") {
		t.Fatal("idle credentials bucket kept past its refill time")
	}
	if !l.has(limitRecoveryAccount, "b") {
		t.Fatal("recovery bucket dropped before its refill time")
	}
	for i := 0; i < limitCredentialsIP.burst; i++ {
		if !l.allow(limitCredentialsIP, "a") {
			t.Fatalf("re-created bucket refused request %d of its burst", i)
		}
	}
}

// TestAuthRateLimiterReadsClockUnderClassLock: the clock is read with the
// class lock held, so concurrent calls see times in lock order and neither
// the LRU nor rate.Limiter.AllowN is handed a time that goes backwards.
func TestAuthRateLimiterReadsClockUnderClassLock(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	var l *authRateLimiter
	reads, unlocked := 0, 0
	l = newAuthRateLimiter(func() time.Time {
		reads++
		if cb, ok := l.classes[limitCredentialsIP.name]; ok && cb.mu.TryLock() {
			unlocked++
			cb.mu.Unlock()
		}
		return now
	})
	l.allow(limitCredentialsIP, "a") // creates the class
	l.allow(limitCredentialsIP, "a")
	l.allow(limitCredentialsIP, "b")
	if reads != 3 {
		t.Fatalf("clock reads = %d, want 3", reads)
	}
	if unlocked != 0 {
		t.Fatalf("clock read without the class lock %d times", unlocked)
	}
}

// TestAuthRateLimiterRebuildsShrunkMap: after idle eviction empties most of
// a large class, its map is replaced so the memory is returned.
func TestAuthRateLimiterRebuildsShrunkMap(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	l := newAuthRateLimiter(func() time.Time { return now })
	c := limitSessionIP
	for i := 0; i < 4*limiterShrinkMin; i++ {
		l.allow(c, fmt.Sprintf("k%d", i))
	}
	cb := l.class(c)
	if cb.peak != 4*limiterShrinkMin {
		t.Fatalf("peak = %d, want %d", cb.peak, 4*limiterShrinkMin)
	}
	now = now.Add(c.refillTime())
	l.allow(c, "survivor")
	if cb.peak != 1 || l.classLen(c) != 1 {
		t.Fatalf("after idle eviction peak = %d, len = %d; want a fresh map with 1 bucket", cb.peak, l.classLen(c))
	}
}

func TestMiddlewareLoggerClientIPBehindProxy(t *testing.T) {
	t.Parallel()

	proxies, err := parseTrustedProxies("10.244.0.0/16")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	req := httptest.NewRequest(http.MethodGet, "/api/healthz", nil)
	req.RemoteAddr = "10.244.1.5:5000"
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.7")
	middlewareLogger(logger, proxies, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(httptest.NewRecorder(), req)
	if out := buf.String(); !strings.Contains(out, `"client_ip":"198.51.100.x"`) {
		t.Fatalf("log line %s, want client_ip 198.51.100.x", out)
	}
}

// TestAuthRateLimiterCapsKeysPerClass: a flood of unique keys (an attacker
// cycling IPv6 /64s or emails) never holds more than limiterMaxKeysPerClass
// buckets in its class, and never evicts or resets another class's buckets.
func TestAuthRateLimiterCapsKeysPerClass(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	l := newAuthRateLimiter(func() time.Time { return now })

	// A victim account is limited in another class before the flood.
	for l.allow(limitCredentialsAccount, "victim") {
	}

	for i := 0; i < 2*limiterMaxKeysPerClass; i++ {
		l.allow(limitRecoveryAccount, fmt.Sprintf("flood-%d@example.test", i))
		if i%1000 == 0 && l.classLen(limitRecoveryAccount) > limiterMaxKeysPerClass {
			t.Fatalf("after %d unique keys the class holds %d buckets, cap %d", i+1, l.classLen(limitRecoveryAccount), limiterMaxKeysPerClass)
		}
	}
	if n := l.classLen(limitRecoveryAccount); n > limiterMaxKeysPerClass {
		t.Fatalf("flooded class holds %d buckets, cap %d", n, limiterMaxKeysPerClass)
	}
	if n := l.classLen(limitCredentialsAccount); n != 1 {
		t.Fatalf("other class holds %d buckets after the flood, want 1", n)
	}
	if l.allow(limitCredentialsAccount, "victim") {
		t.Fatal("the flood of another class reset the victim's limited bucket")
	}
}

// TestAuthRateLimiterEvictsLeastRecentlyUsedAtCap: at the cap the bucket
// used longest ago goes first; a key in active use keeps its state.
func TestAuthRateLimiterEvictsLeastRecentlyUsedAtCap(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	l := newAuthRateLimiter(func() time.Time { return now })
	c := limitCredentialsIP

	l.allow(c, "oldest")
	for i := 1; i < limiterMaxKeysPerClass-1; i++ {
		l.allow(c, fmt.Sprintf("k%d", i))
	}
	for l.allow(c, "hot") {
	}
	if n := l.classLen(c); n != limiterMaxKeysPerClass {
		t.Fatalf("class holds %d buckets, want the cap %d", n, limiterMaxKeysPerClass)
	}

	l.allow(c, "newcomer")
	if n := l.classLen(c); n != limiterMaxKeysPerClass {
		t.Fatalf("class holds %d buckets after one more key, want %d", n, limiterMaxKeysPerClass)
	}
	if l.has(c, "oldest") {
		t.Fatal("least recently used bucket kept at the cap")
	}
	if !l.has(c, "hot") || l.allow(c, "hot") {
		t.Fatal("recently used, limited bucket was evicted or reset")
	}
}

// TestAccountRateKeyIsFixedSize: account buckets are keyed by a fixed-size
// digest of the normalized email, never by the typed string.
func TestAccountRateKeyIsFixedSize(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("a", 240) + "@example.test"
	k1, ok1 := accountRateKey("  " + strings.ToUpper(long) + " ")
	k2, ok2 := accountRateKey(long)
	if !ok1 || !ok2 || k1 != k2 {
		t.Fatalf("normalized emails map to different keys (%v %v)", ok1, ok2)
	}
	if len(k1) != accountRateKeyBytes || strings.Contains(k1, "example") {
		t.Fatalf("account key is %d bytes (%q), want a %d-byte digest", len(k1), k1, accountRateKeyBytes)
	}
	if k3, _ := accountRateKey("other@example.test"); k3 == k1 {
		t.Fatal("different emails share a key")
	}
}
