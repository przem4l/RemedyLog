package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/przem4l/remedylog/internal/requestid"
)

func TestMiddlewareLogger(t *testing.T) {
	t.Parallel()

	t.Run("2XX logs Info", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

		nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
		})
		middlewareLogger(logger, nil, nextHandler).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://testing/api/v1/test", nil))

		logOutput := buf.String()
		if !strings.Contains(logOutput, `"msg":"Served request"`) {
			t.Errorf("expected Served request, got: %s", logOutput)
		}
		if !strings.Contains(logOutput, `"level":"INFO"`) {
			t.Errorf("expected INFO for 2XX, got: %s", logOutput)
		}
		if !strings.Contains(logOutput, `"response_status":201`) {
			t.Errorf("expected response_status:201, got: %s", logOutput)
		}
	})

	t.Run("4XX logs Debug", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

		nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		})
		middlewareLogger(logger, nil, nextHandler).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "http://testing/api/login", nil))

		logOutput := buf.String()
		if !strings.Contains(logOutput, `"msg":"Client error processing request"`) {
			t.Errorf("expected Client error message, got: %s", logOutput)
		}
		if !strings.Contains(logOutput, `"level":"DEBUG"`) {
			t.Errorf("expected DEBUG for 4XX (Linko), got: %s", logOutput)
		}
		if !strings.Contains(logOutput, `"response_status":401`) {
			t.Errorf("expected response_status:401, got: %s", logOutput)
		}
	})

	t.Run("5XX logs Error", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

		nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		})
		middlewareLogger(logger, nil, nextHandler).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://testing/api/boom", nil))

		logOutput := buf.String()
		if !strings.Contains(logOutput, `"level":"ERROR"`) {
			t.Errorf("expected ERROR for 5XX, got: %s", logOutput)
		}
	})
}

func TestMiddlewareRequestID(t *testing.T) {
	t.Parallel()

	t.Run("generates when missing", func(t *testing.T) {
		t.Parallel()
		var seen string
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen = requestid.FromContext(r.Context())
			w.WriteHeader(http.StatusNoContent)
		})
		rec := httptest.NewRecorder()
		middlewareRequestID(next).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

		if seen == "" {
			t.Fatal("expected generated request ID in context")
		}
		if got := rec.Header().Get(requestid.Header); got != seen {
			t.Fatalf("response header %q != context %q", got, seen)
		}
	})

	t.Run("preserves incoming", func(t *testing.T) {
		t.Parallel()
		var seen string
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen = requestid.FromContext(r.Context())
			w.WriteHeader(http.StatusNoContent)
		})
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(requestid.Header, "incoming-id")
		rec := httptest.NewRecorder()
		middlewareRequestID(next).ServeHTTP(rec, req)

		if seen != "incoming-id" {
			t.Fatalf("expected incoming-id in context, got %q", seen)
		}
		if got := rec.Header().Get(requestid.Header); got != "incoming-id" {
			t.Fatalf("expected response header incoming-id, got %q", got)
		}
	})
}
