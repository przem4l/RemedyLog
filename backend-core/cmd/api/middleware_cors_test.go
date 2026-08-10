package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMiddlewareCorsWildcard(t *testing.T) {
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	cfg := apiConfig{CorsOrigin: "*"}
	handlerToTest := cfg.middlewareCors(nextHandler)

	req := httptest.NewRequest(http.MethodOptions, "http://testing", nil)
	w := httptest.NewRecorder()
	handlerToTest.ServeHTTP(w, req)

	res := w.Result()
	defer res.Body.Close()

	if res.StatusCode != http.StatusNoContent {
		t.Errorf("expected status NoContent; got %v", res.StatusCode)
	}

	expectedHeaders := map[string]string{
		"Access-Control-Allow-Origin":  "*",
		"Access-Control-Allow-Methods": "GET, POST, PUT, DELETE, OPTIONS",
		"Access-Control-Allow-Headers": "Authorization, Content-Type",
		"Access-Control-Max-Age":       "86400",
	}
	for key, expectedValue := range expectedHeaders {
		if value := res.Header.Get(key); value != expectedValue {
			t.Errorf("expected header %s to be %q, got %q", key, expectedValue, value)
		}
	}
}

func TestMiddlewareCorsAllowlistReflectsOrigin(t *testing.T) {
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	cfg := apiConfig{CorsOrigin: "https://app.example.com, https://admin.example.com"}
	handler := cfg.middlewareCors(nextHandler)

	req := httptest.NewRequest(http.MethodGet, "http://testing/api/healthz", nil)
	req.Header.Set("Origin", "https://app.example.com")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	res := w.Result()
	defer res.Body.Close()

	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Errorf("expected reflected origin, got %q", got)
	}
	if got := res.Header.Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Errorf("expected credentials true, got %q", got)
	}
	if got := res.Header.Get("Vary"); got != "Origin" {
		t.Errorf("expected Vary Origin, got %q", got)
	}
}

func TestMiddlewareCorsRejectsUnknownOrigin(t *testing.T) {
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	cfg := apiConfig{CorsOrigin: "https://app.example.com"}
	handler := cfg.middlewareCors(nextHandler)

	req := httptest.NewRequest(http.MethodGet, "http://testing/api/healthz", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	res := w.Result()
	defer res.Body.Close()

	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("expected no Allow-Origin for unknown origin, got %q", got)
	}
}
