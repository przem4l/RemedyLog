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
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"go.uber.org/mock/gomock"
)

func TestMiddlewareAuth(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := dbmock.NewMockQuerier(ctrl)
	cfg := &apiConfig{
		DB:        testDB,
		JWTSecret: "test-secret",
		Logger:    slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}

	validUserID := uuid.New()
	validToken, _ := auth.MakeJWT(validUserID, 0, cfg.JWTSecret, time.Hour)
	missingUserID := uuid.New()
	missingUserToken, _ := auth.MakeJWT(missingUserID, 0, cfg.JWTSecret, time.Hour)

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

func TestMiddlewareRequireRole(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := dbmock.NewMockQuerier(ctrl)
	cfg := &apiConfig{
		DB:        testDB,
		JWTSecret: "test-secret",
		Logger:    slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}

	clientID := uuid.New()
	juniorID := uuid.New()
	clientToken, err := auth.MakeJWT(clientID, 0, cfg.JWTSecret, time.Hour)
	if err != nil {
		t.Fatalf("make client jwt: %v", err)
	}
	juniorToken, err := auth.MakeJWT(juniorID, 0, cfg.JWTSecret, time.Hour)
	if err != nil {
		t.Fatalf("make junior jwt: %v", err)
	}

	testDB.EXPECT().GetUserById(gomock.Any(), clientID).Return(database.User{
		ID:   clientID,
		Role: "client",
	}, nil).AnyTimes()
	testDB.EXPECT().GetUserById(gomock.Any(), juniorID).Return(database.User{
		ID:   juniorID,
		Role: "junior",
	}, nil).AnyTimes()

	called := false
	handler := cfg.middlewareRequireRole("junior", func(w http.ResponseWriter, r *http.Request, user database.User) {
		called = true
		w.WriteHeader(http.StatusOK)
	})

	clientReq := httptest.NewRequest(http.MethodGet, "/api/routing-rules", nil)
	clientReq.Header.Set("Authorization", "Bearer "+clientToken)
	clientRec := httptest.NewRecorder()
	handler.ServeHTTP(clientRec, clientReq)
	if clientRec.Code != http.StatusForbidden {
		t.Errorf("client expected 403, got %d", clientRec.Code)
	}
	if called {
		t.Errorf("handler must not run for client")
	}

	called = false
	juniorReq := httptest.NewRequest(http.MethodGet, "/api/routing-rules", nil)
	juniorReq.Header.Set("Authorization", "Bearer "+juniorToken)
	juniorRec := httptest.NewRecorder()
	handler.ServeHTTP(juniorRec, juniorReq)
	if juniorRec.Code != http.StatusOK {
		t.Errorf("junior expected 200, got %d", juniorRec.Code)
	}
	if !called {
		t.Errorf("handler should run for junior")
	}
}

func TestCanDeleteTicket(t *testing.T) {
	ownerID := uuid.New()
	ticket := database.Ticket{UserID: ownerID}

	if !canDeleteTicket(database.User{ID: ownerID, Role: "client"}, ticket) {
		t.Errorf("owner should be able to delete")
	}
	if !canDeleteTicket(database.User{ID: uuid.New(), Role: "senior"}, ticket) {
		t.Errorf("senior should be able to delete")
	}
	if !canDeleteTicket(database.User{ID: uuid.New(), Role: "admin"}, ticket) {
		t.Errorf("admin should be able to delete")
	}
	juniorID := uuid.New()
	assigned := database.Ticket{
		UserID:     ownerID,
		AssignedTo: uuid.NullUUID{UUID: juniorID, Valid: true},
	}
	if canDeleteTicket(database.User{ID: uuid.New(), Role: "junior"}, ticket) {
		t.Errorf("non-owner junior should not delete")
	}
	if canDeleteTicket(database.User{ID: juniorID, Role: "junior"}, assigned) {
		t.Errorf("junior assigned not owner should not delete")
	}
	if canDeleteTicket(database.User{ID: uuid.New(), Role: "mid"}, ticket) {
		t.Errorf("non-owner mid should not delete")
	}
}
