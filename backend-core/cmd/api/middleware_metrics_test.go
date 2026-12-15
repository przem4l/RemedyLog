package main

import (
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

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
	mux := http.NewServeMux()
	mux.Handle("POST /api/tickets/{id}/comments", inner)
	handler := cfg.middlewareMetrics(mux, mux)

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

// TestMetricsPathLabelIsRoutePattern drives requests through the full
// SetupRouter chain and checks the labels of both HTTP metrics: path is the
// matched route pattern without the method, or "unmatched" when no route
// matches (404, 405); method is a known HTTP method or "OTHER". Random paths
// and methods therefore cannot add label values.
func TestMetricsPathLabelIsRoutePattern(t *testing.T) {
	t.Parallel()

	requests := prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "test_route_requests_total", Help: "test"},
		[]string{"method", "path", "status"},
	)
	duration := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{Name: "test_route_request_duration_seconds", Help: "test"},
		[]string{"method", "path"},
	)
	cfg := &apiConfig{
		Logger:                     slog.New(slog.NewJSONHandler(io.Discard, nil)),
		HTTPRequestsTotal:          requests,
		HTTPRequestDurationSeconds: duration,
	}
	router := cfg.SetupRouter()

	scan := "/wp-admin/" + uuid.NewString()[:8] + "/setup.php"
	cases := []struct {
		name, method, path string
		code               int
		wantMethod         string
		wantPath           string
	}{
		{"random 404 path", http.MethodGet, scan, http.StatusNotFound, "GET", "unmatched"},
		{"route with an id", http.MethodGet, "/api/tickets/" + uuid.NewString(), http.StatusUnauthorized, "GET", "/api/tickets/{id}"},
		{"arbitrary method", "FOO1", "/api/tickets", http.StatusMethodNotAllowed, "OTHER", "unmatched"},
		{"another arbitrary method", "FOO2", "/api/tickets/" + uuid.NewString(), http.StatusMethodNotAllowed, "OTHER", "unmatched"},
		{"known method not allowed", http.MethodPost, "/api/livez", http.StatusMethodNotAllowed, "POST", "unmatched"},
		{"HEAD on a GET route", http.MethodHead, "/api/livez", http.StatusOK, "HEAD", "/api/livez"},
		{"double slash redirect", http.MethodGet, "/api//livez", http.StatusTemporaryRedirect, "GET", "/api/livez"},
		{"double slash redirect to nothing", http.MethodGet, "//" + uuid.NewString() + "//x", http.StatusTemporaryRedirect, "GET", "unmatched"},
		{"trailing slash redirect", http.MethodGet, "/debug/pprof", http.StatusTemporaryRedirect, "GET", "/debug/pprof/"},
		{"pprof subtree", http.MethodGet, "/debug/pprof/heap", http.StatusUnauthorized, "GET", "/debug/pprof/"},
	}
	type series struct{ method, path, status string }
	want := map[series]float64{}
	wantDuration := map[series]uint64{}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.code {
			t.Fatalf("%s: %s %s = %d, want %d", tc.name, tc.method, tc.path, rec.Code, tc.code)
		}
		want[series{tc.wantMethod, tc.wantPath, strconv.Itoa(tc.code)}]++
		wantDuration[series{tc.wantMethod, tc.wantPath, ""}]++
	}

	reg := prometheus.NewRegistry()
	reg.MustRegister(requests, duration)
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	got := map[series]float64{}
	gotDuration := map[series]uint64{}
	for _, family := range families {
		for _, metric := range family.GetMetric() {
			var s series
			for _, label := range metric.GetLabel() {
				switch label.GetName() {
				case "method":
					s.method = label.GetValue()
				case "path":
					s.path = label.GetValue()
				case "status":
					s.status = label.GetValue()
				}
			}
			switch family.GetName() {
			case "test_route_requests_total":
				got[s] = metric.GetCounter().GetValue()
			case "test_route_request_duration_seconds":
				gotDuration[s] = metric.GetHistogram().GetSampleCount()
			}
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("http_requests_total series:\n got  %v\n want %v", got, want)
	}
	if !maps.Equal(gotDuration, wantDuration) {
		t.Errorf("http_request_duration_seconds series:\n got  %v\n want %v", gotDuration, wantDuration)
	}
}
