package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
	"go.uber.org/mock/gomock"
)

func TestMiddlewareAuth(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	cfg := &apiConfig{
		DB:        testDB,
		JWTSecret: "test-secret",
		Logger:    slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}

	validUserID := uuid.New()
	validToken, _ := auth.MakeJWT(validUserID, cfg.JWTSecret, time.Hour)
	missingUserID := uuid.New()
	missingUserToken, _ := auth.MakeJWT(missingUserID, cfg.JWTSecret, time.Hour)

	testDB.EXPECT().GetUserById(gomock.Any(), validUserID).Return(database.User{
		ID: validUserID,
	}, nil).AnyTimes()
	testDB.EXPECT().GetUserById(gomock.Any(), missingUserID).Return(database.User{}, sql.ErrNoRows).AnyTimes()

	wasCalled := false
	testHandler := func(w http.ResponseWriter, r *http.Request, user database.User) {
		wasCalled = true
	}

	req1 := httptest.NewRequest("GET", "/api/test", nil)
	rec1 := httptest.NewRecorder()

	cfg.middlewareAuth(testHandler).ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusUnauthorized {
		t.Errorf("Expected 401 Unauthorized for no token, got %d", rec1.Code)
	}
	if wasCalled {
		t.Errorf("Handler should not be called on unauthorized request")
	}

	req2 := httptest.NewRequest("GET", "/api/test", nil)
	req2.Header.Set("Authorization", "Bearer invalid-token")
	rec2 := httptest.NewRecorder()
	wasCalled = false

	cfg.middlewareAuth(testHandler).ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusUnauthorized {
		t.Errorf("Expected 401 Unauthorized for invalid token, got %d", rec2.Code)
	}

	req3 := httptest.NewRequest("GET", "/api/test", nil)
	req3.Header.Set("Authorization", "Bearer "+validToken)
	rec3 := httptest.NewRecorder()
	wasCalled = false

	cfg.middlewareAuth(testHandler).ServeHTTP(rec3, req3)
	if !wasCalled {
		t.Errorf("Handler should be called on valid token")
	}

	req4 := httptest.NewRequest("GET", "/api/test", nil)
	req4.Header.Set("Authorization", "Bearer "+missingUserToken)
	rec4 := httptest.NewRecorder()
	wasCalled = false

	cfg.middlewareAuth(testHandler).ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusUnauthorized {
		t.Errorf("Expected 401 when JWT subject has no user, got %d", rec4.Code)
	}
	if wasCalled {
		t.Errorf("Handler should not be called when user lookup fails")
	}
	var body map[string]string
	if err := json.NewDecoder(rec4.Body).Decode(&body); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	if body["error"] != http.StatusText(http.StatusUnauthorized) {
		t.Errorf("expected generic Unauthorized message, got %q", body["error"])
	}
}
