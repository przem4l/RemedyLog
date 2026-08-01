package main

import (
	"net/http"
	"regexp"
	"strconv"
	"time"
)

var uuidRegex = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

func normalizePath(path string) string {
	return uuidRegex.ReplaceAllString(path, "{id}")
}

func (cfg *apiConfig) middlewareMetrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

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

		normalizedPath := normalizePath(r.URL.Path)

		if cfg.HTTPRequestsTotal != nil {
			cfg.HTTPRequestsTotal.WithLabelValues(r.Method, normalizedPath, status).Inc()
		}
		if cfg.HTTPRequestDurationSeconds != nil {
			cfg.HTTPRequestDurationSeconds.WithLabelValues(r.Method, normalizedPath).Observe(duration)
		}
	})
}
