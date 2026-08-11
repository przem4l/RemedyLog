package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestNormalizePath(t *testing.T) {
	t.Parallel()

	id := uuid.New().String()
	cases := []struct {
		in   string
		want string
	}{
		{in: "/api/tickets", want: "/api/tickets"},
		{in: "/api/tickets/" + id, want: "/api/tickets/{id}"},
		{in: "/api/tickets/" + id + "/comments", want: "/api/tickets/{id}/comments"},
		{in: "/metrics", want: "/metrics"},
	}

	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			if got := normalizePath(tc.in); got != tc.want {
				t.Fatalf("normalizePath(%q)=%q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestMiddlewareMetricsAndEndpoint(t *testing.T) {
	t.Parallel()

	reg := prometheus.NewRegistry()
	requests := prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "test_http_requests_total", Help: "test"},
		[]string{"method", "path", "status"},
	)
	duration := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{Name: "test_http_request_duration_seconds", Help: "test"},
		[]string{"method", "path"},
	)
	reg.MustRegister(requests, duration)

	cfg := &apiConfig{
		HTTPRequestsTotal:          requests,
		HTTPRequestDurationSeconds: duration,
	}

	ticketID := uuid.New().String()
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, "ok")
	})
	handler := cfg.middlewareMetrics(inner)

	req := httptest.NewRequest(http.MethodPost, "/api/tickets/"+ticketID+"/comments", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rec.Code)
	}

	got := testutil.ToFloat64(requests.WithLabelValues("POST", "/api/tickets/{id}/comments", "201"))
	if got != 1 {
		t.Fatalf("expected counter 1 for normalized path, got %v", got)
	}

	metricsHandler := promhttp.HandlerFor(reg, promhttp.HandlerOpts{})
	metricsReq := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	metricsRec := httptest.NewRecorder()
	metricsHandler.ServeHTTP(metricsRec, metricsReq)

	if metricsRec.Code != http.StatusOK {
		t.Fatalf("expected /metrics 200, got %d", metricsRec.Code)
	}
	body := metricsRec.Body.String()
	if !strings.Contains(body, "test_http_requests_total") {
		t.Fatalf("expected metrics body to include counter name, got: %s", body)
	}
	if strings.Contains(body, ticketID) {
		t.Fatalf("metrics must not leak raw UUID path segments: %s", body)
	}
}
