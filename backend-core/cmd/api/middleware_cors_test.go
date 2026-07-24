package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMiddlewareCors(t *testing.T) {
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	cfg := apiConfig{
		CorsOrigin: "*",
	}

	handlerToTest := cfg.middlewareCors(nextHandler)

	req := httptest.NewRequest(http.MethodOptions, "http://testing", nil)
	w := httptest.NewRecorder()

	handlerToTest.ServeHTTP(w, req)

	res := w.Result()
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		t.Errorf("expected status OK; got %v", res.StatusCode)
	}

	expectedHeaders := map[string]string{
		"Access-Control-Allow-Origin":  "*",
		"Access-Control-Allow-Methods": "GET, POST, PUT, DELETE, OPTIONS",
		"Access-Control-Allow-Headers": "Authorization, Content-Type",
	}

	for key, expectedValue := range expectedHeaders {
		if value := res.Header.Get(key); value != expectedValue {
			t.Errorf("expected header %s to be %q, got %q", key, expectedValue, value)
		}
	}
}
