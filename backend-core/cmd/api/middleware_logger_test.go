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

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})

	handlerToTest := middlewareLogger(logger, nextHandler)

	req := httptest.NewRequest(http.MethodGet, "http://testing/api/v1/test", nil)
	w := httptest.NewRecorder()

	handlerToTest.ServeHTTP(w, req)

	logOutput := buf.String()

	if !strings.Contains(logOutput, `"msg":"Served request"`) {
		t.Errorf("expected log to contain Served request, got: %s", logOutput)
	}
	if !strings.Contains(logOutput, `"method":"GET"`) {
		t.Errorf("expected log to contain method:GET, got: %s", logOutput)
	}
	if !strings.Contains(logOutput, `"path":"/api/v1/test"`) {
		t.Errorf("expected log to contain path:/api/v1/test, got: %s", logOutput)
	}
	if !strings.Contains(logOutput, `"response_status":201`) {
		t.Errorf("expected log to contain response_status:201, got: %s", logOutput)
	}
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
