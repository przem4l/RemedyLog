package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
	validToken := database.RefreshToken{
		Token:     "valid_refresh_token",
		UserID:    testUser.ID,
		ExpiresAt: time.Now().Add(time.Hour),
	}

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
				db.EXPECT().ClaimRefreshToken(gomock.Any(), "valid_refresh_token").Return(validToken, nil).Times(1)
				db.EXPECT().GetUserById(gomock.Any(), testUser.ID).Return(testUser, nil).Times(1)
				db.EXPECT().CreateRefreshToken(gomock.Any(), gomock.Any()).Return(database.RefreshToken{}, nil).Times(1)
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
				db.EXPECT().ClaimRefreshToken(gomock.Any(), "invalid_token").Return(database.RefreshToken{}, sql.ErrNoRows).Times(1)
				db.EXPECT().GetRefreshToken(gomock.Any(), "invalid_token").Return(database.RefreshToken{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusUnauthorized,
		},
		{
			name:        "Reuse Detected",
			tokenHeader: "Bearer reused_token",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().ClaimRefreshToken(gomock.Any(), "reused_token").Return(database.RefreshToken{}, sql.ErrNoRows).Times(1)
				db.EXPECT().GetRefreshToken(gomock.Any(), "reused_token").Return(database.RefreshToken{
					Token:     "reused_token",
					UserID:    testUser.ID,
					ExpiresAt: time.Now().Add(time.Hour),
					RevokedAt: sql.NullTime{Time: time.Now(), Valid: true},
				}, nil).Times(1)
				db.EXPECT().RevokeAllRefreshTokensForUser(gomock.Any(), testUser.ID).Return(nil).Times(1)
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

func TestHandlerChangeInitialPassword(t *testing.T) {
	hashedPassword, _ := bcrypt.GenerateFromPassword([]byte("Oldpass1!"), bcrypt.DefaultCost)
	testUser := database.User{
		ID:             uuid.New(),
		Email:          "test@example.com",
		HashedPassword: string(hashedPassword),
	}

	cases := []struct {
		name         string
		reqBody      interface{}
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Success Revokes Refresh Tokens",
			reqBody: map[string]string{
				"email":        "test@example.com",
				"old_password": "Oldpass1!",
				"new_password": "Newpass1!",
			},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserByEmail(gomock.Any(), "test@example.com").Return(testUser, nil).Times(1)
				db.EXPECT().UpdateUserPassword(gomock.Any(), gomock.Any()).Return(testUser, nil).Times(1)
				db.EXPECT().RevokeAllRefreshTokensForUser(gomock.Any(), testUser.ID).Return(nil).Times(1)
				db.EXPECT().CreateRefreshToken(gomock.Any(), gomock.Any()).Return(database.RefreshToken{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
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
			req := httptest.NewRequest("POST", "/api/users/change-password", bytes.NewReader(bodyBytes))
			rec := httptest.NewRecorder()

			cfg.handlerChangeInitialPassword(rec, req)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestHandlerForgotPassword(t *testing.T) {
	testUser := database.User{
		ID:    uuid.New(),
		Email: "test@example.com",
	}

	t.Run("Unknown email is 200 without storing a token", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		testDB := database.NewMockQuerier(ctrl)
		testDB.EXPECT().GetUserByEmail(gomock.Any(), "nobody@example.com").Return(database.User{}, sql.ErrNoRows).Times(1)
		mailer := &stubMailer{}
		cfg := &apiConfig{
			DB:        testDB,
			Logger:    slog.New(slog.NewJSONHandler(io.Discard, nil)),
			JWTSecret: "secret",
			Mailer:    mailer,
		}

		bodyBytes, _ := json.Marshal(map[string]string{"email": "nobody@example.com"})
		req := httptest.NewRequest("POST", "/api/users/forgot-password", bytes.NewReader(bodyBytes))
		rec := httptest.NewRecorder()
		cfg.handlerForgotPassword(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("Expected status 200, got %d. Body: %s", rec.Code, rec.Body.String())
		}
		assertForgotPasswordBody(t, rec.Body.Bytes())
		if mailer.calls != 0 {
			t.Errorf("unknown email must not send mail")
		}
	})

	t.Run("Known email sends mail and never returns reset_token", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		testDB := database.NewMockQuerier(ctrl)
		testDB.EXPECT().GetUserByEmail(gomock.Any(), testUser.Email).Return(testUser, nil).Times(1)
		testDB.EXPECT().DeleteUnusedPasswordResetTokensForUser(gomock.Any(), testUser.ID).Return(nil).Times(1)
		testDB.EXPECT().CreatePasswordResetToken(gomock.Any(), gomock.Any()).Return(database.PasswordResetToken{}, nil).Times(1)
		mailer := &stubMailer{}
		cfg := &apiConfig{
			DB:         testDB,
			Logger:     slog.New(slog.NewJSONHandler(io.Discard, nil)),
			JWTSecret:  "secret",
			CorsOrigin: "http://localhost:8081",
			Mailer:     mailer,
		}

		bodyBytes, _ := json.Marshal(map[string]string{"email": testUser.Email})
		req := httptest.NewRequest("POST", "/api/users/forgot-password", bytes.NewReader(bodyBytes))
		rec := httptest.NewRecorder()
		cfg.handlerForgotPassword(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("Expected status 200, got %d. Body: %s", rec.Code, rec.Body.String())
		}
		assertForgotPasswordBody(t, rec.Body.Bytes())
		if mailer.calls != 1 || mailer.to != testUser.Email {
			t.Fatalf("mailer calls=%d to=%q", mailer.calls, mailer.to)
		}
		if !strings.Contains(mailer.url, "/reset-password?token=") {
			t.Errorf("reset link = %q", mailer.url)
		}
	})

	t.Run("SMTP failure still returns 200 without reset_token", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		testDB := database.NewMockQuerier(ctrl)
		testDB.EXPECT().GetUserByEmail(gomock.Any(), testUser.Email).Return(testUser, nil).Times(1)
		testDB.EXPECT().DeleteUnusedPasswordResetTokensForUser(gomock.Any(), testUser.ID).Return(nil).Times(1)
		testDB.EXPECT().CreatePasswordResetToken(gomock.Any(), gomock.Any()).Return(database.PasswordResetToken{}, nil).Times(1)
		cfg := &apiConfig{
			DB:        testDB,
			Logger:    slog.New(slog.NewJSONHandler(io.Discard, nil)),
			JWTSecret: "secret",
			Mailer:    &stubMailer{err: errors.New("smtp down")},
		}

		bodyBytes, _ := json.Marshal(map[string]string{"email": testUser.Email})
		req := httptest.NewRequest("POST", "/api/users/forgot-password", bytes.NewReader(bodyBytes))
		rec := httptest.NewRecorder()
		cfg.handlerForgotPassword(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("Expected status 200, got %d. Body: %s", rec.Code, rec.Body.String())
		}
		assertForgotPasswordBody(t, rec.Body.Bytes())
	})

	t.Run("Empty email is 400", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		testDB := database.NewMockQuerier(ctrl)
		cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

		bodyBytes, _ := json.Marshal(map[string]string{"email": "  "})
		req := httptest.NewRequest("POST", "/api/users/forgot-password", bytes.NewReader(bodyBytes))
		rec := httptest.NewRecorder()
		cfg.handlerForgotPassword(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("Expected status 400, got %d. Body: %s", rec.Code, rec.Body.String())
		}
	})
}

type stubMailer struct {
	err   error
	to    string
	url   string
	calls int
}

func (s *stubMailer) SendPasswordReset(_ context.Context, to, resetURL string) error {
	s.calls++
	s.to = to
	s.url = resetURL
	return s.err
}

func assertForgotPasswordBody(t *testing.T, raw []byte) {
	t.Helper()
	var body map[string]string
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["message"] == "" {
		t.Errorf("expected generic message")
	}
	if _, ok := body["reset_token"]; ok {
		t.Errorf("must not return reset_token")
	}
}

func TestHandlerResetPassword(t *testing.T) {
	testUser := database.User{
		ID:    uuid.New(),
		Email: "test@example.com",
	}

	t.Run("Success issues a session", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		testDB := database.NewMockQuerier(ctrl)
		testDB.EXPECT().ConsumePasswordResetToken(gomock.Any(), gomock.Any()).Return(database.PasswordResetToken{UserID: testUser.ID}, nil).Times(1)
		testDB.EXPECT().UpdateUserPassword(gomock.Any(), gomock.Any()).Return(testUser, nil).Times(1)
		testDB.EXPECT().RevokeAllRefreshTokensForUser(gomock.Any(), testUser.ID).Return(nil).Times(1)
		testDB.EXPECT().CreateRefreshToken(gomock.Any(), gomock.Any()).Return(database.RefreshToken{}, nil).Times(1)
		cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

		bodyBytes, _ := json.Marshal(map[string]string{"token": "raw-reset-token", "new_password": "Newpass1!"})
		req := httptest.NewRequest("POST", "/api/users/reset-password", bytes.NewReader(bodyBytes))
		rec := httptest.NewRecorder()
		cfg.handlerResetPassword(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("Expected status 200, got %d. Body: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("Unknown token is 400", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		testDB := database.NewMockQuerier(ctrl)
		testDB.EXPECT().ConsumePasswordResetToken(gomock.Any(), gomock.Any()).Return(database.PasswordResetToken{}, sql.ErrNoRows).Times(1)
		cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

		bodyBytes, _ := json.Marshal(map[string]string{"token": "nope", "new_password": "Newpass1!"})
		req := httptest.NewRequest("POST", "/api/users/reset-password", bytes.NewReader(bodyBytes))
		rec := httptest.NewRecorder()
		cfg.handlerResetPassword(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("Expected status 400, got %d. Body: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("Weak password is 400", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		testDB := database.NewMockQuerier(ctrl)
		cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

		bodyBytes, _ := json.Marshal(map[string]string{"token": "raw-reset-token", "new_password": "short"})
		req := httptest.NewRequest("POST", "/api/users/reset-password", bytes.NewReader(bodyBytes))
		rec := httptest.NewRecorder()
		cfg.handlerResetPassword(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("Expected status 400, got %d. Body: %s", rec.Code, rec.Body.String())
		}
	})
}
