package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"go.uber.org/mock/gomock"
	"golang.org/x/crypto/bcrypt"
)

func TestHandlerLogin(t *testing.T) {
	testUser := database.User{
		ID:    uuid.New(),
		Email: "test@example.com",
	}
	hashedPassword, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.DefaultCost)
	testUser.HashedPassword = string(hashedPassword)

	cases := []struct {
		name         string
		reqBody      interface{}
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Success",
			reqBody: map[string]string{
				"email":    "test@example.com",
				"password": "password123",
			},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserByEmail(gomock.Any(), "test@example.com").Return(testUser, nil).Times(1)
				db.EXPECT().CreateRefreshToken(gomock.Any(), gomock.Any()).Return(database.RefreshToken{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name: "User Not Found",
			reqBody: map[string]string{
				"email":    "wrong@example.com",
				"password": "password123",
			},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserByEmail(gomock.Any(), "wrong@example.com").Return(database.User{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusUnauthorized,
		},
		{
			name: "Wrong Password",
			reqBody: map[string]string{
				"email":    "test@example.com",
				"password": "wrongpassword",
			},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserByEmail(gomock.Any(), "test@example.com").Return(testUser, nil).Times(1)
			},
			expectedCode: http.StatusUnauthorized,
		},
		{
			name: "Password Change Required",
			reqBody: map[string]string{
				"email":    "test@example.com",
				"password": "password123",
			},
			setupMocks: func(db *database.MockQuerier) {
				userRequiresChange := testUser
				userRequiresChange.RequiresPasswordChange = true
				db.EXPECT().GetUserByEmail(gomock.Any(), "test@example.com").Return(userRequiresChange, nil).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

			bodyBytes, _ := json.Marshal(tc.reqBody)
			req := httptest.NewRequest("POST", "/api/login", bytes.NewReader(bodyBytes))
			rec := httptest.NewRecorder()

			cfg.handlerLogin(rec, req)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
			if tc.expectedCode == http.StatusUnauthorized {
				var body map[string]string
				if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
					t.Fatalf("decode error body: %v", err)
				}
				if body["error"] != "Incorrect email or password" {
					t.Errorf("expected Chirpy-style login error, got %q", body["error"])
				}
			}
		})
	}
}

func TestHandlerRefresh(t *testing.T) {
	testUser := database.User{ID: uuid.New()}

	cases := []struct {
		name         string
		tokenHeader  string
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name:        "Success",
			tokenHeader: "Bearer valid_refresh_token",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserFromRefreshToken(gomock.Any(), "valid_refresh_token").Return(testUser, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name:         "Missing Token",
			tokenHeader:  "",
			setupMocks:   func(db *database.MockQuerier) {},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:        "Invalid Token",
			tokenHeader: "Bearer invalid_token",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserFromRefreshToken(gomock.Any(), "invalid_token").Return(database.User{}, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusUnauthorized,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

			req := httptest.NewRequest("POST", "/api/refresh", nil)
			if tc.tokenHeader != "" {
				req.Header.Set("Authorization", tc.tokenHeader)
			}
			rec := httptest.NewRecorder()

			cfg.handlerRefresh(rec, req)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}

func TestHandlerRevoke(t *testing.T) {
	cases := []struct {
		name         string
		tokenHeader  string
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name:        "Success",
			tokenHeader: "Bearer valid_refresh_token",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().RevokeRefreshToken(gomock.Any(), "valid_refresh_token").Return(nil).Times(1)
			},
			expectedCode: http.StatusNoContent,
		},
		{
			name:         "Missing Token",
			tokenHeader:  "",
			setupMocks:   func(db *database.MockQuerier) {},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:        "DB Error",
			tokenHeader: "Bearer db_error_token",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().RevokeRefreshToken(gomock.Any(), "db_error_token").Return(errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

			req := httptest.NewRequest("POST", "/api/revoke", nil)
			if tc.tokenHeader != "" {
				req.Header.Set("Authorization", tc.tokenHeader)
			}
			rec := httptest.NewRecorder()

			cfg.handlerRevoke(rec, req)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}
