package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type mockPinger struct {
	err error
}

func (m mockPinger) PingContext(context.Context) error {
	return m.err
}

func TestHandlerReadiness(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		pingErr      error
		expectedCode int
		expectedBody string
	}{
		{
			name:         "OK when database pings",
			pingErr:      nil,
			expectedCode: http.StatusOK,
			expectedBody: "OK",
		},
		{
			name:         "503 when database unreachable",
			pingErr:      errors.New("connection refused"),
			expectedCode: http.StatusServiceUnavailable,
			expectedBody: "database unreachable",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cfg := &apiConfig{
				sqlDB:  mockPinger{err: tc.pingErr},
				Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)),
			}

			req := httptest.NewRequest(http.MethodGet, "/api/healthz", nil)
			rec := httptest.NewRecorder()
			cfg.handlerReadiness(rec, req)

			if rec.Code != tc.expectedCode {
				t.Fatalf("expected status %d, got %d", tc.expectedCode, rec.Code)
			}
			if !strings.Contains(rec.Body.String(), tc.expectedBody) {
				t.Fatalf("expected body to contain %q, got %q", tc.expectedBody, rec.Body.String())
			}
		})
	}
}

// TestLivezDoesNotTouchDatabase pins the liveness probe contract: /api/livez
// answers 200 while the process serves HTTP, even when the database is
// gone, so a database outage does not restart every API pod. Readiness
// (/api/healthz) still reports the outage.
func TestLivezDoesNotTouchDatabase(t *testing.T) {
	t.Parallel()

	db, err := sql.Open("postgres", "postgres://user:password@127.0.0.1:1/none?sslmode=disable")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_ = db.Close() // every PingContext now fails with "sql: database is closed"

	cfg := &apiConfig{
		sqlDB:  db,
		Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}
	router := cfg.SetupRouter()

	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}

	live := get("/api/livez")
	if live.Code != http.StatusOK || live.Body.String() != "OK" {
		t.Fatalf("GET /api/livez = %d %q, want 200 \"OK\"", live.Code, live.Body.String())
	}
	if ready := get("/api/healthz"); ready.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /api/healthz = %d, want 503 with the database closed", ready.Code)
	}
}
