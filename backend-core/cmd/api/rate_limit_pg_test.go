package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/przem4l/remedylog/internal/auth"
)

// limitReq is one request sent straight into the router, so the test sets
// RemoteAddr and X-Forwarded-For as a proxy or a client would.
type limitReq struct {
	path   string
	remote string
	xff    []string
	bearer string
	body   any
}

func (h *limitHarness) send(req limitReq) (int, []byte) {
	h.t.Helper()
	var rdr io.Reader = http.NoBody
	if req.body != nil {
		b, err := json.Marshal(req.body)
		if err != nil {
			h.t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	r := httptest.NewRequest(http.MethodPost, req.path, rdr)
	r.RemoteAddr = req.remote
	r.Header.Set("Content-Type", "application/json")
	for _, v := range req.xff {
		r.Header.Add("X-Forwarded-For", v)
	}
	if req.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+req.bearer)
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, r)
	return rec.Code, rec.Body.Bytes()
}

// untilLimited sends next(i) for i = 0, 1, ... until a 429 and returns i.
// It fails the test when max requests pass without one.
func (h *limitHarness) untilLimited(max int, next func(i int) limitReq) int {
	h.t.Helper()
	for i := 0; i < max; i++ {
		if code, _ := h.send(next(i)); code == http.StatusTooManyRequests {
			return i
		}
	}
	h.t.Fatalf("no 429 after %d requests", max)
	return -1
}

func badLogin(remote string, xff []string, i int) limitReq {
	return limitReq{
		path:   "/api/login",
		remote: remote,
		xff:    xff,
		body:   map[string]string{"email": fmt.Sprintf("nobody-%d@example.test", i), "password": "wrong"},
	}
}

// recordingMailer keeps the reset tokens it was asked to send.
type recordingMailer struct {
	mu     sync.Mutex
	tokens []string
}

func (m *recordingMailer) SendPasswordReset(_ context.Context, _, resetURL string) error {
	u, err := url.Parse(resetURL)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens = append(m.tokens, u.Query().Get("token"))
	return nil
}

func (m *recordingMailer) SendTicketNotice(context.Context, string, string, string) error { return nil }

func TestAuthRateLimitPG(t *testing.T) {
	env := newPGEnv(t)
	const proxy = "10.244.1.5:41000"
	const trusted = "10.244.0.0/16"

	t.Run("two clients behind a trusted proxy get separate buckets", func(t *testing.T) {
		h := newLimitHarness(t, env.cfg, trusted)
		clientA := []string{"198.51.100.7"}
		h.untilLimited(50, func(i int) limitReq { return badLogin(proxy, clientA, i) })

		if code, body := h.send(badLogin(proxy, []string{"198.51.100.8"}, 1000)); code != http.StatusUnauthorized {
			t.Fatalf("client B behind the same proxy: status = %d, want 401; %s", code, body)
		}
		// A spoofed leftmost entry does not give client A a new bucket.
		if code, _ := h.send(badLogin(proxy, []string{"203.0.113.99, 198.51.100.7"}, 1001)); code != http.StatusTooManyRequests {
			t.Fatalf("client A with a spoofed leftmost entry: status = %d, want 429", code)
		}
		// The rightmost untrusted entry is the client, even with more trusted hops after it.
		if code, _ := h.send(badLogin(proxy, []string{"203.0.113.99, 198.51.100.7", "10.244.7.7"}, 1002)); code != http.StatusTooManyRequests {
			t.Fatalf("client A through a second trusted hop: status = %d, want 429", code)
		}
	})

	t.Run("X-Forwarded-For from an untrusted peer is ignored", func(t *testing.T) {
		h := newLimitHarness(t, env.cfg, trusted)
		h.untilLimited(50, func(i int) limitReq {
			return badLogin("203.0.113.9:5000", []string{fmt.Sprintf("192.0.2.%d", i+1)}, i)
		})
	})

	t.Run("refresh traffic does not use up the login budget", func(t *testing.T) {
		h := newLimitHarness(t, env.cfg, "")
		const ip = "203.0.113.20:5000"
		for i := 0; i < 15; i++ {
			if code, body := h.send(limitReq{path: "/api/refresh", remote: ip, bearer: "not-a-token"}); code != http.StatusUnauthorized {
				t.Fatalf("refresh %d: status = %d, want 401; %s", i, code, body)
			}
		}
		if code, body := h.send(badLogin(ip, nil, 0)); code != http.StatusUnauthorized {
			t.Fatalf("login after refreshes: status = %d, want 401; %s", code, body)
		}
	})

	t.Run("per-account limit across IPs, same for known and unknown email", func(t *testing.T) {
		h := newLimitHarness(t, env.cfg, "")
		known := env.passwordUser("Rightpass1!")
		attempt := func(email, prefix string) (int, []byte) {
			for i := 0; i < 30; i++ {
				code, body := h.send(limitReq{
					path:   "/api/login",
					remote: fmt.Sprintf("%s.%d:5000", prefix, i+1),
					body:   map[string]string{"email": email, "password": "Wrongpass1!"},
				})
				if code == http.StatusTooManyRequests {
					return i, body
				}
				if code != http.StatusUnauthorized {
					t.Fatalf("%s attempt %d: status = %d; %s", email, i, code, body)
				}
			}
			t.Fatalf("%s: no 429 after 30 attempts from different IPs", email)
			return 0, nil
		}
		nKnown, bodyKnown := attempt(strings.ToUpper(known.Email), "198.51.100")
		nUnknown, bodyUnknown := attempt("Nobody-At-All@example.test", "192.0.2")
		if nKnown != nUnknown || !bytes.Equal(bodyKnown, bodyUnknown) {
			t.Fatalf("known email limited at %d with %s, unknown at %d with %s; want the same", nKnown, bodyKnown, nUnknown, bodyUnknown)
		}
		// The account bucket is shared with the first-login password change.
		code, body := h.send(limitReq{
			path:   "/api/users/change-password",
			remote: "203.0.113.200:5000",
			body:   map[string]string{"email": known.Email, "old_password": "Rightpass1!", "new_password": "Newpass1!"},
		})
		if code != http.StatusTooManyRequests {
			t.Fatalf("change-password for a limited account: status = %d, want 429; %s", code, body)
		}
	})

	t.Run("forgot-password over the per-email limit: same 200, no new token or mail", func(t *testing.T) {
		h := newLimitHarness(t, env.cfg, "")
		mailer := &recordingMailer{}
		env.cfg.Mailer = mailer
		env.cfg.runBackground = func(fn func()) { fn() }
		t.Cleanup(func() { env.cfg.Mailer, env.cfg.runBackground = nil, nil })
		user := env.passwordUser("Rightpass1!")

		var first []byte
		const requests = 12
		for i := 0; i < requests; i++ {
			code, body := h.send(limitReq{
				path:   "/api/users/forgot-password",
				remote: fmt.Sprintf("198.51.100.%d:5000", i+1),
				body:   map[string]string{"email": user.Email},
			})
			if code != http.StatusOK {
				t.Fatalf("forgot %d: status = %d, want 200; %s", i, code, body)
			}
			if first == nil {
				first = body
			} else if !bytes.Equal(body, first) {
				t.Fatalf("forgot %d body %s differs from %s", i, body, first)
			}
		}
		mailer.mu.Lock()
		sent := append([]string(nil), mailer.tokens...)
		mailer.mu.Unlock()
		if len(sent) == 0 || len(sent) >= requests {
			t.Fatalf("mails sent = %d of %d requests, want at least one and fewer than all", len(sent), requests)
		}
		var stored string
		err := env.db.QueryRow(`SELECT token_hash FROM password_reset_tokens WHERE user_id = $1 AND used_at IS NULL`, user.ID).Scan(&stored)
		if err != nil && err != sql.ErrNoRows {
			t.Fatal(err)
		}
		if stored != auth.HashOpaqueToken(sent[len(sent)-1]) {
			t.Fatal("the live reset token is not the last mailed one: a limited request wrote a token")
		}
	})

	t.Run("recovery-IP limit on reset-password, shared with forgot-password", func(t *testing.T) {
		h := newLimitHarness(t, env.cfg, "")
		const ip = "203.0.113.30:5000"
		badReset := func(remote string, i int) limitReq {
			return limitReq{
				path:   "/api/users/reset-password",
				remote: remote,
				body:   map[string]string{"token": fmt.Sprintf("no-such-token-%d", i), "new_password": "Newpass1!"},
			}
		}
		for i := 0; i < limitRecoveryIP.burst; i++ {
			if code, body := h.send(badReset(ip, i)); code != http.StatusBadRequest {
				t.Fatalf("reset %d within the burst: status = %d, want 400; %s", i, code, body)
			}
		}
		if code, body := h.send(badReset(ip, 100)); code != http.StatusTooManyRequests {
			t.Fatalf("reset over the per-IP burst: status = %d, want 429; %s", code, body)
		}
		if code, body := h.send(limitReq{
			path: "/api/users/forgot-password", remote: ip,
			body: map[string]string{"email": "nobody@example.test"},
		}); code != http.StatusTooManyRequests {
			t.Fatalf("forgot from the IP that used up the recovery bucket: status = %d, want 429; %s", code, body)
		}
		if code, body := h.send(badReset("203.0.113.31:5000", 101)); code != http.StatusBadRequest {
			t.Fatalf("reset from another IP: status = %d, want 400; %s", code, body)
		}
	})

	t.Run("IPv6 clients share a bucket per /64", func(t *testing.T) {
		h := newLimitHarness(t, env.cfg, "")
		h.untilLimited(50, func(i int) limitReq { return badLogin("[2001:db8:1:2::1]:5000", nil, i) })
		if code, _ := h.send(badLogin("[2001:db8:1:2:ffff:ffff:ffff:fffe]:5000", nil, 1000)); code != http.StatusTooManyRequests {
			t.Fatalf("same /64: status = %d, want 429", code)
		}
		if code, _ := h.send(badLogin("[2001:db8:1:3::1]:5000", nil, 1001)); code != http.StatusUnauthorized {
			t.Fatalf("other /64: status = %d, want 401", code)
		}
	})

	t.Run("idle buckets are evicted", func(t *testing.T) {
		h := newLimitHarness(t, env.cfg, "")
		for i := 1; i <= 3; i++ {
			h.send(limitReq{path: "/api/refresh", remote: fmt.Sprintf("203.0.113.%d:5000", i), bearer: "x"})
		}
		if n := h.keys(); n != 3 {
			t.Fatalf("buckets = %d, want 3", n)
		}
		h.advance(2 * time.Hour)
		h.send(limitReq{path: "/api/refresh", remote: "203.0.113.4:5000", bearer: "x"})
		if n := h.keys(); n != 1 {
			t.Fatalf("buckets after two idle hours = %d, want 1 (only the new client)", n)
		}
	})
}
