package main

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"go.uber.org/mock/gomock"
)

func TestMiddlewareAuth(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	cfg := &apiConfig{
		DB: testDB,
	}

	testDB.EXPECT().GetUserByApiKey(gomock.Any(), "false-key").Return(database.User{}, sql.ErrNoRows).AnyTimes()
	testDB.EXPECT().GetUserByApiKey(gomock.Any(), "valid-key").Return(database.User{
		ID:     uuid.New(),
		ApiKey: "valid-key",
	}, nil).AnyTimes()

	wasCalled := false
	testHandler := func(w http.ResponseWriter, r *http.Request, user database.User) {
		wasCalled = true
	}

	req1 := httptest.NewRequest("GET", "/api/test", nil)
	rec1 := httptest.NewRecorder()

	cfg.middlewareAuth(testHandler).ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusUnauthorized {
		t.Errorf("Expected 401 Unauthorized for no api key, got %d", rec1.Code)
	}
	if wasCalled {
		t.Errorf("Handler should not be called on unauthorized request")
	}

	req2 := httptest.NewRequest("GET", "/api/test", nil)
	req2.Header.Set("Authorization", "ApiKey false-key")
	rec2 := httptest.NewRecorder()
	wasCalled = false

	cfg.middlewareAuth(testHandler).ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusNotFound {
		t.Errorf("Expected 404 Not Found for invalid api key, got %d", rec2.Code)
	}

	req3 := httptest.NewRequest("GET", "/api/test", nil)
	req3.Header.Set("Authorization", "ApiKey valid-key")
	rec3 := httptest.NewRecorder()
	wasCalled = false

	cfg.middlewareAuth(testHandler).ServeHTTP(rec3, req3)
	if !wasCalled {
		t.Errorf("Handler should be called on valid api key")
	}
}
