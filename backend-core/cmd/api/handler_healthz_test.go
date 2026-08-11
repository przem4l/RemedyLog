package main

import (
	"context"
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
