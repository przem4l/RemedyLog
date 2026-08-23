package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMiddlewareAuthRateLimit(t *testing.T) {
	t.Parallel()

	cfg := &apiConfig{authLimiter: newAuthRateLimiter()}
	called := 0
	handler := cfg.middlewareAuthRateLimit(func(w http.ResponseWriter, r *http.Request) {
		called++
		w.WriteHeader(http.StatusOK)
	})

	allowed := 0
	limited := 0
	for i := 0; i < authRateBurst+3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
		req.RemoteAddr = "203.0.113.10:12345"
		rec := httptest.NewRecorder()
		handler(rec, req)
		switch rec.Code {
		case http.StatusOK:
			allowed++
		case http.StatusTooManyRequests:
			limited++
		default:
			t.Fatalf("unexpected status %d", rec.Code)
		}
	}

	if allowed != authRateBurst {
		t.Fatalf("allowed = %d, want burst %d", allowed, authRateBurst)
	}
	if limited < 1 {
		t.Fatal("expected at least one 429")
	}
	if called != allowed {
		t.Fatalf("handler called %d times, want %d", called, allowed)
	}
}
