package main

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// unmatchedRouteLabel is the path label of requests no route matches (404,
// 405), so random paths cannot grow the label set.
const unmatchedRouteLabel = "unmatched"

// otherMethodLabel is the method label of requests whose method is not a
// standard one the API can serve. net/http accepts any token as a method,
// so the raw method would let a client add label values without bound.
const otherMethodLabel = "OTHER"

// methodLabel returns method if it is one the API can serve, otherwise
// otherMethodLabel.
func methodLabel(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return method
	}
	return otherMethodLabel
}

// routeMatcher finds the route pattern for a request; *http.ServeMux
// implements it.
type routeMatcher interface {
	Handler(r *http.Request) (h http.Handler, pattern string)
}

// routeLabel returns the path part of the route pattern that routes
// matches for r, for example "/api/tickets/{id}", or unmatchedRouteLabel.
func routeLabel(routes routeMatcher, r *http.Request) string {
	_, pattern := routes.Handler(r)
	if pattern == "" {
		return unmatchedRouteLabel
	}
	// A pattern is "[METHOD ][HOST]/path"; this API registers no hosts.
	if i := strings.IndexByte(pattern, ' '); i >= 0 {
		pattern = pattern[i+1:]
	}
	if !strings.HasPrefix(pattern, "/") {
		return unmatchedRouteLabel
	}
	return pattern
}

// middlewareMetrics records http_requests_total and
// http_request_duration_seconds with the route pattern from routes as the
// path label and methodLabel as the method label. It runs outside the router, so it asks routes for the pattern
// instead of reading r.Pattern (set only on the request the mux receives).
func (cfg *apiConfig) middlewareMetrics(routes routeMatcher, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		path := routeLabel(routes, r)
		method := methodLabel(r.Method)

		var statusCode *int
		if wrapper, ok := w.(*responseWriterWrapper); ok {
			statusCode = &wrapper.statusCode
			next.ServeHTTP(w, r)
		} else {
			wrapper := &responseWriterWrapper{
				ResponseWriter: w,
				statusCode:     http.StatusOK,
			}
			statusCode = &wrapper.statusCode
			next.ServeHTTP(wrapper, r)
		}

		duration := time.Since(start).Seconds()
		status := strconv.Itoa(*statusCode)

		if cfg.HTTPRequestsTotal != nil {
			cfg.HTTPRequestsTotal.WithLabelValues(method, path, status).Inc()
		}
		if cfg.HTTPRequestDurationSeconds != nil {
			cfg.HTTPRequestDurationSeconds.WithLabelValues(method, path).Observe(duration)
		}
	})
}
