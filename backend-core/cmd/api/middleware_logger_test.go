package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMiddlewareLogger(t *testing.T) {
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
