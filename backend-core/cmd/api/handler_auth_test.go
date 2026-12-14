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
	"github.com/przem4l/remedylog/internal/auth"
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
				db.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(testUser, nil).Times(1)
				db.EXPECT().CreateRefreshToken(gomock.Any(), gomock.Any()).Return(database.RefreshToken{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name: "Password changed after the check is 401 without a session",
			reqBody: map[string]string{
				"email":    "test@example.com",
				"password": "password123",
			},
			setupMocks: func(db *database.MockQuerier) {
				changed := testUser
				changed.HashedPassword = "$2a$10$another"
				db.EXPECT().GetUserByEmail(gomock.Any(), "test@example.com").Return(testUser, nil).Times(1)
				db.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(changed, nil).Times(1)
			},
			expectedCode: http.StatusUnauthorized,
		},
		{
			name: "Token version bumped after the check is 401 without a session",
			reqBody: map[string]string{
				"email":    "test@example.com",
				"password": "password123",
			},
			setupMocks: func(db *database.MockQuerier) {
				bumped := testUser
				bumped.TokenVersion++
				db.EXPECT().GetUserByEmail(gomock.Any(), "test@example.com").Return(testUser, nil).Times(1)
				db.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(bumped, nil).Times(1)
			},
			expectedCode: http.StatusUnauthorized,
		},
		{
			name: "User deleted after the check is 401",
			reqBody: map[string]string{
				"email":    "test@example.com",
				"password": "password123",
			},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserByEmail(gomock.Any(), "test@example.com").Return(testUser, nil).Times(1)
				db.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(database.User{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusUnauthorized,
		},
		{
			name: "User lock error is 500",
			reqBody: map[string]string{
				"email":    "test@example.com",
				"password": "password123",
			},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserByEmail(gomock.Any(), "test@example.com").Return(testUser, nil).Times(1)
				db.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(database.User{}, errors.New("connection reset")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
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
				db.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(userRequiresChange, nil).Times(1)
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
			cfg := &apiConfig{DB: testDB, runTx: passthroughTx(testDB), Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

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
		TokenHash: auth.HashOpaqueToken("valid_refresh_token"),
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
				db.EXPECT().GetRefreshToken(gomock.Any(), auth.HashOpaqueToken("valid_refresh_token")).Return(validToken, nil).Times(1)
				db.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(testUser, nil).Times(1)
				db.EXPECT().ClaimRefreshToken(gomock.Any(), auth.HashOpaqueToken("valid_refresh_token")).Return(validToken, nil).Times(1)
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
				db.EXPECT().GetRefreshToken(gomock.Any(), auth.HashOpaqueToken("invalid_token")).Return(database.RefreshToken{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusUnauthorized,
		},
		{
			name:        "Reuse Detected",
			tokenHeader: "Bearer reused_token",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetRefreshToken(gomock.Any(), auth.HashOpaqueToken("reused_token")).Return(database.RefreshToken{
					TokenHash: auth.HashOpaqueToken("reused_token"),
					UserID:    testUser.ID,
					ExpiresAt: time.Now().Add(time.Hour),
					RevokedAt: sql.NullTime{Time: time.Now(), Valid: true},
				}, nil).Times(3)
				db.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(testUser, nil).Times(2)
				db.EXPECT().ClaimRefreshToken(gomock.Any(), auth.HashOpaqueToken("reused_token")).Return(database.RefreshToken{}, sql.ErrNoRows).Times(1)
				db.EXPECT().RevokeAllRefreshTokensForUser(gomock.Any(), testUser.ID).Return(nil).Times(1)
				db.EXPECT().BumpUserTokenVersion(gomock.Any(), testUser.ID).Return(nil).Times(1)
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
			cfg := &apiConfig{DB: testDB, runTx: passthroughTx(testDB), Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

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
				db.EXPECT().RevokeRefreshToken(gomock.Any(), auth.HashOpaqueToken("valid_refresh_token")).Return(nil).Times(1)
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
				db.EXPECT().RevokeRefreshToken(gomock.Any(), auth.HashOpaqueToken("db_error_token")).Return(errors.New("db error")).Times(1)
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
				db.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(testUser, nil).Times(1)
				db.EXPECT().UpdateUserPassword(gomock.Any(), gomock.Any()).Return(testUser, nil).Times(1)
				db.EXPECT().DeleteUnusedPasswordResetTokensForUser(gomock.Any(), testUser.ID).Return(nil).Times(1)
				db.EXPECT().DeleteRefreshTokensForUser(gomock.Any(), testUser.ID).Return(nil).Times(1)
				db.EXPECT().CreateRefreshToken(gomock.Any(), gomock.Any()).Return(database.RefreshToken{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name: "Password changed after the check is 401 and writes nothing",
			reqBody: map[string]string{
				"email":        "test@example.com",
				"old_password": "Oldpass1!",
				"new_password": "Newpass1!",
			},
			setupMocks: func(db *database.MockQuerier) {
				changed := testUser
				changed.HashedPassword = "$2a$10$another"
				db.EXPECT().GetUserByEmail(gomock.Any(), "test@example.com").Return(testUser, nil).Times(1)
				db.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(changed, nil).Times(1)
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
			cfg := &apiConfig{DB: testDB, runTx: passthroughTx(testDB), Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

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
	wantBody, err := json.Marshal(struct {
		Message string `json:"message"`
	}{Message: forgotPasswordMessage})
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name      string
		email     string
		smtpErr   error
		found     bool
		wantMails int
	}{
		{name: "unknown email", email: "nobody@example.com", found: false, wantMails: 0},
		{name: "known email smtp success", email: testUser.Email, found: true, wantMails: 1},
		{name: "known email smtp failure", email: testUser.Email, found: true, smtpErr: errors.New("smtp down"), wantMails: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()
			testDB := database.NewMockQuerier(ctrl)
			if !tc.found {
				testDB.EXPECT().GetUserByEmail(gomock.Any(), tc.email).Return(database.User{}, sql.ErrNoRows).Times(1)
			} else {
				testDB.EXPECT().GetUserByEmail(gomock.Any(), tc.email).Return(testUser, nil).Times(1)
				testDB.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(testUser, nil).Times(1)
				testDB.EXPECT().DeleteUnusedPasswordResetTokensForUser(gomock.Any(), testUser.ID).Return(nil).Times(1)
				testDB.EXPECT().CreatePasswordResetToken(gomock.Any(), gomock.Any()).Return(database.PasswordResetToken{}, nil).Times(1)
			}
			mailer := &stubMailer{err: tc.smtpErr}
			cfg := &apiConfig{
				DB:         testDB,
				runTx:      passthroughTx(testDB),
				Logger:     slog.New(slog.NewJSONHandler(io.Discard, nil)),
				JWTSecret:  "secret",
				CorsOrigin: "http://localhost:8081",
				Mailer:     mailer,
				// Run the post-response token write and mail inline so the
				// assertions below see them.
				runBackground: func(fn func()) { fn() },
			}

			bodyBytes, _ := json.Marshal(map[string]string{"email": tc.email})
			req := httptest.NewRequest("POST", "/api/users/forgot-password", bytes.NewReader(bodyBytes))
			rec := httptest.NewRecorder()
			cfg.handlerForgotPassword(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("Expected status 200, got %d. Body: %s", rec.Code, rec.Body.String())
			}
			if !bytes.Equal(rec.Body.Bytes(), wantBody) {
				t.Errorf("body = %s, want %s", rec.Body.Bytes(), wantBody)
			}
			if mailer.calls != tc.wantMails {
				t.Errorf("mailer calls = %d, want %d", mailer.calls, tc.wantMails)
			}
			if tc.wantMails == 1 {
				if mailer.to != testUser.Email {
					t.Errorf("mail to = %q", mailer.to)
				}
				if !strings.Contains(mailer.url, "/reset-password?token=") {
					t.Errorf("reset link = %q", mailer.url)
				}
			}
		})
	}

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

func (s *stubMailer) SendTicketNotice(_ context.Context, to, subject, body string) error {
	s.calls++
	s.to = to
	s.url = subject + "\n" + body
	return s.err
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
		testDB.EXPECT().GetPasswordResetTokenUser(gomock.Any(), gomock.Any()).Return(testUser.ID, nil).Times(1)
		testDB.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(testUser, nil).Times(1)
		testDB.EXPECT().ConsumePasswordResetToken(gomock.Any(), gomock.Any()).Return(database.PasswordResetToken{UserID: testUser.ID}, nil).Times(1)
		testDB.EXPECT().UpdateUserPassword(gomock.Any(), gomock.Any()).Return(testUser, nil).Times(1)
		testDB.EXPECT().DeleteUnusedPasswordResetTokensForUser(gomock.Any(), testUser.ID).Return(nil).Times(1)
		testDB.EXPECT().DeleteRefreshTokensForUser(gomock.Any(), testUser.ID).Return(nil).Times(1)
		testDB.EXPECT().CreateRefreshToken(gomock.Any(), gomock.Any()).Return(database.RefreshToken{}, nil).Times(1)
		cfg := &apiConfig{DB: testDB, runTx: passthroughTx(testDB), Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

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
		testDB.EXPECT().GetPasswordResetTokenUser(gomock.Any(), gomock.Any()).Return(uuid.Nil, sql.ErrNoRows).Times(1)
		cfg := &apiConfig{DB: testDB, runTx: passthroughTx(testDB), Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

		bodyBytes, _ := json.Marshal(map[string]string{"token": "nope", "new_password": "Newpass1!"})
		req := httptest.NewRequest("POST", "/api/users/reset-password", bytes.NewReader(bodyBytes))
		rec := httptest.NewRecorder()
		cfg.handlerResetPassword(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("Expected status 400, got %d. Body: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("Blank token is 400 without a lookup", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		testDB := database.NewMockQuerier(ctrl)
		cfg := &apiConfig{DB: testDB, runTx: passthroughTx(testDB), Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

		bodyBytes, _ := json.Marshal(map[string]string{"token": " \t ", "new_password": "Newpass1!"})
		req := httptest.NewRequest("POST", "/api/users/reset-password", bytes.NewReader(bodyBytes))
		rec := httptest.NewRecorder()
		cfg.handlerResetPassword(rec, req)

		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Reset token is required") {
			t.Errorf("got %d %s, want 400 Reset token is required", rec.Code, rec.Body.String())
		}
	})

	t.Run("Token is trimmed and hashed before the lookup", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		testDB := database.NewMockQuerier(ctrl)
		testDB.EXPECT().GetPasswordResetTokenUser(gomock.Any(), auth.HashOpaqueToken("raw-reset-token")).Return(uuid.Nil, sql.ErrNoRows).Times(1)
		cfg := &apiConfig{DB: testDB, runTx: passthroughTx(testDB), Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

		bodyBytes, _ := json.Marshal(map[string]string{"token": " raw-reset-token ", "new_password": "Newpass1!"})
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
		cfg := &apiConfig{DB: testDB, runTx: passthroughTx(testDB), Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

		bodyBytes, _ := json.Marshal(map[string]string{"token": "raw-reset-token", "new_password": "short"})
		req := httptest.NewRequest("POST", "/api/users/reset-password", bytes.NewReader(bodyBytes))
		rec := httptest.NewRecorder()
		cfg.handlerResetPassword(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("Expected status 400, got %d. Body: %s", rec.Code, rec.Body.String())
		}
	})
}

func TestHandlerPasswordPolicy(t *testing.T) {
	cfg := &apiConfig{Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
	req := httptest.NewRequest(http.MethodGet, "/api/password-policy", nil)
	rec := httptest.NewRecorder()
	cfg.handlerPasswordPolicy(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body.String())
	}

	var body struct {
		MinLength int `json:"min_length"`
		Rules     []struct {
			ID        string `json:"id"`
			Label     string `json:"label"`
			MinLength int    `json:"min_length"`
			Pattern   string `json:"pattern"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.MinLength != 8 {
		t.Fatalf("min_length=%d", body.MinLength)
	}
	if len(body.Rules) != 4 {
		t.Fatalf("rules=%d", len(body.Rules))
	}
	if body.Rules[0].ID != "min_length" || body.Rules[0].MinLength != 8 {
		t.Fatalf("first rule %+v", body.Rules[0])
	}
	if body.Rules[3].Pattern == "" {
		t.Fatalf("special pattern missing")
	}
}
