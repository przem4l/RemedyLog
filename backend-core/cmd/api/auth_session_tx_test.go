package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
	"golang.org/x/crypto/bcrypt"
)

// txSpy is a txRunner that runs fn against txDB, a mock distinct from
// cfg.DB, and records how often it ran and what fn returned. A non-nil
// result is what makes sqlTxRunner roll back.
type txSpy struct {
	txDB  database.Querier
	calls int
	errs  []error
}

func (s *txSpy) run(_ context.Context, fn func(database.Querier) error) error {
	s.calls++
	err := fn(s.txDB)
	s.errs = append(s.errs, err)
	return err
}

func (s *txSpy) rolledBack() bool {
	return len(s.errs) > 0 && s.errs[len(s.errs)-1] != nil
}

// TestHandlerRefreshErrorPaths pins the status code of every refresh error
// path and which Querier each call goes through: stored token read, user
// lock, claim, and the new token insert run on the transaction Querier, so a
// failure after the claim rolls the claim back. An unclaimable token is
// classified in a second transaction, where reuse revokes all refresh
// tokens and bumps token_version together.
func TestHandlerRefreshErrorPaths(t *testing.T) {
	const raw = "raw-refresh-token"
	hash := auth.HashOpaqueToken(raw) // queries take the hash, never the raw token
	userID := uuid.New()
	claimed := database.RefreshToken{UserID: userID, ExpiresAt: time.Now().Add(time.Hour)}
	dbDown := errors.New("connection reset by peer")
	// storedHash captures what the success case writes, so the test can
	// check it is the hash of the raw token returned to the client.
	var storedHash string
	captureHash := func(_ context.Context, p database.CreateRefreshTokenParams) (database.RefreshToken, error) {
		storedHash = p.TokenHash
		return database.RefreshToken{}, nil
	}

	// lockedUser expects the reads that come before the claim: the stored
	// row (to learn the user) and the user row lock, both in the tx.
	lockedUser := func(txDB *dbmock.MockQuerier, stored database.RefreshToken) []any {
		return []any{
			txDB.EXPECT().GetRefreshToken(gomock.Any(), hash).Return(stored, nil),
			txDB.EXPECT().LockUserForUpdate(gomock.Any(), userID).Return(database.User{ID: userID}, nil),
		}
	}
	revoked := database.RefreshToken{UserID: userID, RevokedAt: sql.NullTime{Time: time.Now(), Valid: true}}
	expired := database.RefreshToken{UserID: userID, ExpiresAt: time.Now().Add(-time.Hour)}

	// claimMiss expects the refresh transaction up to a claim that matches
	// no row; the handler then opens the unclaimable-token transaction.
	claimMiss := func(txDB *dbmock.MockQuerier, stored database.RefreshToken) []any {
		return append(lockedUser(txDB, stored),
			txDB.EXPECT().ClaimRefreshToken(gomock.Any(), hash).Return(database.RefreshToken{}, sql.ErrNoRows))
	}
	// reuse expects both transactions up to the revoke: the reuse
	// transaction reads the token, locks the user, and reads the token
	// again under the lock.
	reuse := func(txDB *dbmock.MockQuerier) []any {
		return append(claimMiss(txDB, revoked),
			txDB.EXPECT().GetRefreshToken(gomock.Any(), hash).Return(revoked, nil),
			txDB.EXPECT().LockUserForUpdate(gomock.Any(), userID).Return(database.User{ID: userID}, nil),
			txDB.EXPECT().GetRefreshToken(gomock.Any(), hash).Return(revoked, nil))
	}

	cases := []struct {
		name         string
		setup        func(db, txDB *dbmock.MockQuerier)
		wantCode     int
		wantTxCalls  int
		wantRollback bool
	}{
		{
			name: "success locks the user, claims and creates in one tx",
			setup: func(db, txDB *dbmock.MockQuerier) {
				gomock.InOrder(append(lockedUser(txDB, claimed),
					txDB.EXPECT().ClaimRefreshToken(gomock.Any(), hash).Return(claimed, nil),
					txDB.EXPECT().CreateRefreshToken(gomock.Any(), gomock.Any()).DoAndReturn(captureHash),
				)...)
			},
			wantCode:    http.StatusOK,
			wantTxCalls: 1,
		},
		{
			name: "stored token read infrastructure error is 500",
			setup: func(db, txDB *dbmock.MockQuerier) {
				txDB.EXPECT().GetRefreshToken(gomock.Any(), hash).Return(database.RefreshToken{}, dbDown)
			},
			wantCode:     http.StatusInternalServerError,
			wantTxCalls:  1,
			wantRollback: true,
		},
		{
			name: "claim infrastructure error is 500",
			setup: func(db, txDB *dbmock.MockQuerier) {
				lockedUser(txDB, claimed)
				txDB.EXPECT().ClaimRefreshToken(gomock.Any(), hash).Return(database.RefreshToken{}, dbDown)
			},
			wantCode:     http.StatusInternalServerError,
			wantTxCalls:  1,
			wantRollback: true,
		},
		{
			name: "lookup after a claim miss fails is 500",
			setup: func(db, txDB *dbmock.MockQuerier) {
				gomock.InOrder(append(claimMiss(txDB, revoked),
					txDB.EXPECT().GetRefreshToken(gomock.Any(), hash).Return(database.RefreshToken{}, dbDown),
				)...)
			},
			wantCode:     http.StatusInternalServerError,
			wantTxCalls:  2,
			wantRollback: true,
		},
		{
			name: "unknown token is 401 without a second transaction",
			setup: func(db, txDB *dbmock.MockQuerier) {
				txDB.EXPECT().GetRefreshToken(gomock.Any(), hash).Return(database.RefreshToken{}, sql.ErrNoRows)
			},
			wantCode:     http.StatusUnauthorized,
			wantTxCalls:  1,
			wantRollback: true,
		},
		{
			name: "expired unrevoked token is 401 without revoke-all",
			setup: func(db, txDB *dbmock.MockQuerier) {
				gomock.InOrder(append(claimMiss(txDB, expired),
					txDB.EXPECT().GetRefreshToken(gomock.Any(), hash).Return(expired, nil),
				)...)
			},
			wantCode:     http.StatusUnauthorized,
			wantTxCalls:  2,
			wantRollback: true,
		},
		{
			name: "reuse locks the user, revokes all and bumps the version in one tx, then 401",
			setup: func(db, txDB *dbmock.MockQuerier) {
				gomock.InOrder(append(reuse(txDB),
					txDB.EXPECT().RevokeAllRefreshTokensForUser(gomock.Any(), userID).Return(nil),
					txDB.EXPECT().BumpUserTokenVersion(gomock.Any(), userID).Return(nil),
				)...)
			},
			wantCode:    http.StatusUnauthorized,
			wantTxCalls: 2,
		},
		{
			name: "reuse with failing revoke-all is 500",
			setup: func(db, txDB *dbmock.MockQuerier) {
				gomock.InOrder(append(reuse(txDB),
					txDB.EXPECT().RevokeAllRefreshTokensForUser(gomock.Any(), userID).Return(dbDown),
				)...)
			},
			wantCode:     http.StatusInternalServerError,
			wantTxCalls:  2,
			wantRollback: true,
		},
		{
			name: "reuse with failing version bump is 500 and rolls back the revoke",
			setup: func(db, txDB *dbmock.MockQuerier) {
				gomock.InOrder(append(reuse(txDB),
					txDB.EXPECT().RevokeAllRefreshTokensForUser(gomock.Any(), userID).Return(nil),
					txDB.EXPECT().BumpUserTokenVersion(gomock.Any(), userID).Return(dbDown),
				)...)
			},
			wantCode:     http.StatusInternalServerError,
			wantTxCalls:  2,
			wantRollback: true,
		},
		{
			name: "reuse with failing user lock is 500",
			setup: func(db, txDB *dbmock.MockQuerier) {
				gomock.InOrder(append(claimMiss(txDB, revoked),
					txDB.EXPECT().GetRefreshToken(gomock.Any(), hash).Return(revoked, nil),
					txDB.EXPECT().LockUserForUpdate(gomock.Any(), userID).Return(database.User{}, dbDown),
				)...)
			},
			wantCode:     http.StatusInternalServerError,
			wantTxCalls:  2,
			wantRollback: true,
		},
		{
			name: "token deleted by a password change before the lock is 401 without revoke-all",
			setup: func(db, txDB *dbmock.MockQuerier) {
				gomock.InOrder(append(claimMiss(txDB, revoked),
					txDB.EXPECT().GetRefreshToken(gomock.Any(), hash).Return(revoked, nil),
					txDB.EXPECT().LockUserForUpdate(gomock.Any(), userID).Return(database.User{ID: userID}, nil),
					txDB.EXPECT().GetRefreshToken(gomock.Any(), hash).Return(database.RefreshToken{}, sql.ErrNoRows),
				)...)
			},
			wantCode:     http.StatusUnauthorized,
			wantTxCalls:  2,
			wantRollback: true,
		},
		{
			name: "user lock infrastructure error is 500 and rolls back",
			setup: func(db, txDB *dbmock.MockQuerier) {
				txDB.EXPECT().GetRefreshToken(gomock.Any(), hash).Return(claimed, nil)
				txDB.EXPECT().LockUserForUpdate(gomock.Any(), userID).Return(database.User{}, dbDown)
			},
			wantCode:     http.StatusInternalServerError,
			wantTxCalls:  1,
			wantRollback: true,
		},
		{
			name: "missing user is 401",
			setup: func(db, txDB *dbmock.MockQuerier) {
				txDB.EXPECT().GetRefreshToken(gomock.Any(), hash).Return(claimed, nil)
				txDB.EXPECT().LockUserForUpdate(gomock.Any(), userID).Return(database.User{}, sql.ErrNoRows)
			},
			wantCode:     http.StatusUnauthorized,
			wantTxCalls:  1,
			wantRollback: true,
		},
		{
			name: "new token insert failure is 500 and rolls back the claim",
			setup: func(db, txDB *dbmock.MockQuerier) {
				lockedUser(txDB, claimed)
				txDB.EXPECT().ClaimRefreshToken(gomock.Any(), hash).Return(claimed, nil)
				txDB.EXPECT().CreateRefreshToken(gomock.Any(), gomock.Any()).Return(database.RefreshToken{}, dbDown)
			},
			wantCode:     http.StatusInternalServerError,
			wantTxCalls:  1,
			wantRollback: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			db := dbmock.NewMockQuerier(ctrl)
			txDB := dbmock.NewMockQuerier(ctrl)
			tc.setup(db, txDB)
			spy := &txSpy{txDB: txDB}
			cfg := &apiConfig{DB: db, runTx: spy.run, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

			req := httptest.NewRequest(http.MethodPost, "/api/refresh", nil)
			req.Header.Set("Authorization", "Bearer "+raw)
			rec := httptest.NewRecorder()
			cfg.handlerRefresh(rec, req)

			if rec.Code != tc.wantCode {
				t.Errorf("status = %d, want %d; %s", rec.Code, tc.wantCode, rec.Body.String())
			}
			if spy.calls != tc.wantTxCalls {
				t.Errorf("transaction runs = %d, want %d", spy.calls, tc.wantTxCalls)
			}
			if spy.rolledBack() != tc.wantRollback {
				t.Errorf("rolled back = %v, want %v (fn errors %v)", spy.rolledBack(), tc.wantRollback, spy.errs)
			}
			if tc.wantCode == http.StatusOK {
				var out struct {
					RefreshToken string `json:"refresh_token"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
					t.Fatal(err)
				}
				if storedHash == out.RefreshToken || storedHash != auth.HashOpaqueToken(out.RefreshToken) {
					t.Errorf("stored %q, want the SHA-256 of the returned token %q", storedHash, out.RefreshToken)
				}
			}
		})
	}
}

// TestHandlerPasswordWritesInOneTx: reset and initial change run every step
// (user lock, consume, password update, delete unused reset links, delete all
// refresh tokens, new refresh token) on the
// transaction Querier in one runner call; any failure returns an error from
// the runner, which rolls everything back.
func TestHandlerPasswordWritesInOneTx(t *testing.T) {
	oldHash, err := bcrypt.GenerateFromPassword([]byte("Oldpass1!"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	user := database.User{ID: uuid.New(), Email: "pw@example.com", HashedPassword: string(oldHash)}
	dbDown := errors.New("connection reset by peer")
	newPasswordIsHashed := gomock.Cond(func(x any) bool {
		p, ok := x.(database.UpdateUserPasswordParams)
		return ok && p.ID == user.ID && bcrypt.CompareHashAndPassword([]byte(p.HashedPassword), []byte("Newpass1!")) == nil
	})

	// writes expects the tx calls in order. The call at failAt returns an
	// error and later calls are not expected; failAt < 0 means all succeed.
	writes := func(txDB *dbmock.MockQuerier, reset bool, failAt int) {
		type write struct {
			expect func() *gomock.Call
			fail   func(*gomock.Call)
		}
		var steps []write
		if reset {
			steps = append(steps, write{
				func() *gomock.Call {
					return txDB.EXPECT().GetPasswordResetTokenUser(gomock.Any(), gomock.Any()).Return(user.ID, nil)
				},
				func(c *gomock.Call) { c.Return(uuid.Nil, dbDown) },
			})
		}
		// Both flows lock the user row before any write.
		steps = append(steps, write{
			func() *gomock.Call {
				return txDB.EXPECT().LockUserForUpdate(gomock.Any(), user.ID).Return(user, nil)
			},
			func(c *gomock.Call) { c.Return(database.User{}, dbDown) },
		})
		if reset {
			steps = append(steps, write{
				func() *gomock.Call {
					return txDB.EXPECT().ConsumePasswordResetToken(gomock.Any(), gomock.Any()).Return(database.PasswordResetToken{UserID: user.ID}, nil)
				},
				func(c *gomock.Call) { c.Return(database.PasswordResetToken{}, dbDown) },
			})
		}
		steps = append(steps,
			write{
				func() *gomock.Call {
					return txDB.EXPECT().UpdateUserPassword(gomock.Any(), newPasswordIsHashed).Return(user, nil)
				},
				func(c *gomock.Call) { c.Return(database.User{}, dbDown) },
			},
			write{
				func() *gomock.Call {
					return txDB.EXPECT().DeleteUnusedPasswordResetTokensForUser(gomock.Any(), user.ID).Return(nil)
				},
				func(c *gomock.Call) { c.Return(dbDown) },
			},
			write{
				func() *gomock.Call {
					return txDB.EXPECT().DeleteRefreshTokensForUser(gomock.Any(), user.ID).Return(nil)
				},
				func(c *gomock.Call) { c.Return(dbDown) },
			},
			write{
				func() *gomock.Call {
					return txDB.EXPECT().CreateRefreshToken(gomock.Any(), gomock.Any()).Return(database.RefreshToken{}, nil)
				},
				func(c *gomock.Call) { c.Return(database.RefreshToken{}, dbDown) },
			},
		)
		var calls []any
		for i, st := range steps {
			c := st.expect()
			calls = append(calls, c)
			if i == failAt {
				st.fail(c)
				break
			}
		}
		gomock.InOrder(calls...)
	}

	for _, flow := range []struct {
		name  string
		reset bool
		steps int
	}{
		{name: "reset", reset: true, steps: 7},
		{name: "initial change", reset: false, steps: 5},
	} {
		for failAt := -1; failAt < flow.steps; failAt++ {
			name := flow.name + " success"
			wantCode := http.StatusOK
			if failAt >= 0 {
				name = fmt.Sprintf("%s fails at write %d", flow.name, failAt+1)
				wantCode = http.StatusInternalServerError
			}
			t.Run(name, func(t *testing.T) {
				ctrl := gomock.NewController(t)
				db := dbmock.NewMockQuerier(ctrl)
				txDB := dbmock.NewMockQuerier(ctrl)
				writes(txDB, flow.reset, failAt)
				spy := &txSpy{txDB: txDB}
				cfg := &apiConfig{DB: db, runTx: spy.run, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}

				var body map[string]string
				var path string
				var handler http.HandlerFunc
				if flow.reset {
					body = map[string]string{"token": "raw-reset-token", "new_password": "Newpass1!"}
					path, handler = "/api/users/reset-password", cfg.handlerResetPassword
				} else {
					db.EXPECT().GetUserByEmail(gomock.Any(), user.Email).Return(user, nil)
					body = map[string]string{"email": user.Email, "old_password": "Oldpass1!", "new_password": "Newpass1!"}
					path, handler = "/api/users/change-password", cfg.handlerChangeInitialPassword
				}
				b, _ := json.Marshal(body)
				rec := httptest.NewRecorder()
				handler(rec, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b)))

				if rec.Code != wantCode {
					t.Errorf("status = %d, want %d; %s", rec.Code, wantCode, rec.Body.String())
				}
				if spy.calls != 1 {
					t.Errorf("transaction runs = %d, want 1", spy.calls)
				}
				if spy.rolledBack() != (failAt >= 0) {
					t.Errorf("rolled back = %v, want %v", spy.rolledBack(), failAt >= 0)
				}
			})
		}
	}

	t.Run("reset with an unknown token is 400 and rolls back", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := dbmock.NewMockQuerier(ctrl)
		txDB := dbmock.NewMockQuerier(ctrl)
		txDB.EXPECT().GetPasswordResetTokenUser(gomock.Any(), gomock.Any()).Return(uuid.Nil, sql.ErrNoRows)
		spy := &txSpy{txDB: txDB}
		cfg := &apiConfig{DB: db, runTx: spy.run, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), JWTSecret: "secret"}
		b, _ := json.Marshal(map[string]string{"token": "nope", "new_password": "Newpass1!"})
		rec := httptest.NewRecorder()
		cfg.handlerResetPassword(rec, httptest.NewRequest(http.MethodPost, "/api/users/reset-password", bytes.NewReader(b)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400; %s", rec.Code, rec.Body.String())
		}
		if !spy.rolledBack() {
			t.Error("unknown token did not roll back")
		}
	})
}
