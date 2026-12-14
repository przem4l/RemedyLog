package main

import (
	"net/http"
	"strings"
)

// apiContentSecurityPolicy forbids everything: API responses are JSON or an
// attachment the SPA fetches with fetch() and shows through a blob: URL, so
// none of them should ever run, load, or be framed as a document.
const apiContentSecurityPolicy = "default-src 'none'; frame-ancestors 'none'"

// middlewareSecurityHeaders sets the security headers on every /api
// response. Cache-Control: no-store because responses carry tokens and
// private data. Handlers may still set their own Content-Type and
// Content-Disposition (attachment download).
func middlewareSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Cache-Control", "no-store")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Content-Security-Policy", apiContentSecurityPolicy)
		}
		next.ServeHTTP(w, r)
	})
}
