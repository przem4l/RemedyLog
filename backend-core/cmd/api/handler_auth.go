package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/requestid"
	"golang.org/x/crypto/bcrypt"
)

// dummyPasswordHash is used by login and initial password change when the
// email is unknown, so bcrypt still runs (timing).
// #nosec G101 -- not a credential; fixed sentinel for CompareHashAndPassword
const dummyPasswordHash = "$2b$10$T6KHxaBkJHE9eC3TF/7qa.qNfZxmRzSbgnwBTK6QMhM30qvjSsHwe"

func (cfg *apiConfig) handlerLogin(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	type parameters struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	user, userFound, ok := cfg.loadUserForPasswordCheck(w, r, ctx, params.Email)
	if !ok {
		return
	}

	hash := dummyPasswordHash
	if userFound {
		hash = user.HashedPassword
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(params.Password)); err != nil || !userFound {
		cfg.respondWithError(w, r, http.StatusUnauthorized, "Incorrect email or password", errors.New("invalid email or password"))
		return
	}

	if user.RequiresPasswordChange {
		cfg.respondWithError(w, r, http.StatusForbidden, http.StatusText(http.StatusForbidden), errors.New("PASSWORD_CHANGE_REQUIRED"))
		return
	}

	accessToken, refreshToken, err := cfg.issueTokens(ctx, user.ID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't create session: %w", err))
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token"`
		User         User   `json:"user"`
	}{
		Token:        accessToken,
		RefreshToken: refreshToken,
		User:         databaseUserToUser(user),
	})

}

func (cfg *apiConfig) handlerChangeInitialPassword(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	type parameters struct {
		Email       string `json:"email"`
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	user, userFound, ok := cfg.loadUserForPasswordCheck(w, r, ctx, params.Email)
	if !ok {
		return
	}

	hash := dummyPasswordHash
	if userFound {
		hash = user.HashedPassword
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(params.OldPassword)); err != nil || !userFound {
		cfg.respondWithError(w, r, http.StatusUnauthorized, "Incorrect email or password", errors.New("invalid email or password"))
		return
	}

	if err := auth.ValidatePassword(params.NewPassword); err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(params.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't hash new password: %w", err))
		return
	}

	updatedUser, accessToken, refreshToken, err := cfg.replacePasswordTx(ctx, string(hashedPassword), func(database.Querier) (uuid.UUID, error) {
		return user.ID, nil
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't change password: %w", err))
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token"`
		User         User   `json:"user"`
	}{
		Token:        accessToken,
		RefreshToken: refreshToken,
		User:         databaseUserToUser(updatedUser),
	})

}

// errRefreshNotClaimable and errRefreshUserMissing end the refresh
// transaction (rolling it back) for outcomes that are 401, not 500.
var (
	errRefreshNotClaimable = errors.New("refresh token not claimable")
	errRefreshUserMissing  = errors.New("refresh token user not found")
)

func (cfg *apiConfig) handlerRefresh(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	refreshToken, err := auth.GetBearerToken(r.Header)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Couldn't find token", err)
		return
	}

	// Only the hash is stored; the raw token exists in the header and the
	// response body.
	tokenHash := auth.HashOpaqueToken(refreshToken)

	// Claim and the new refresh token commit together: if anything after the
	// claim fails, the claim rolls back and the same token still works on
	// retry instead of looking like reuse.
	var accessToken, newRefreshToken string
	err = cfg.withTx(ctx, func(q database.Querier) error {
		claimed, err := q.ClaimRefreshToken(ctx, tokenHash)
		if errors.Is(err, sql.ErrNoRows) {
			return errRefreshNotClaimable
		}
		if err != nil {
			return fmt.Errorf("couldn't claim refresh token: %w", err)
		}
		user, err := q.GetUserById(ctx, claimed.UserID)
		if errors.Is(err, sql.ErrNoRows) {
			return errRefreshUserMissing
		}
		if err != nil {
			return fmt.Errorf("couldn't get user for refresh token: %w", err)
		}
		accessToken, newRefreshToken, err = cfg.issueTokensWith(ctx, q, user.ID)
		return err
	})
	switch {
	case err == nil:
	case errors.Is(err, errRefreshNotClaimable):
		cfg.respondUnclaimableRefresh(w, r, ctx, tokenHash)
		return
	case errors.Is(err, errRefreshUserMissing):
		cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), err)
		return
	default:
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't refresh session: %w", err))
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token"`
	}{
		Token:        accessToken,
		RefreshToken: newRefreshToken,
	})

}

// respondUnclaimableRefresh answers a refresh token that could not be
// claimed, by its hash. Unknown or expired tokens are 401. A revoked token is
// reuse: every refresh token of the user is revoked, then 401. Database
// errors are 500, so the client keeps its session and can retry.
func (cfg *apiConfig) respondUnclaimableRefresh(w http.ResponseWriter, r *http.Request, ctx context.Context, tokenHash string) {
	existing, err := cfg.DB.GetRefreshToken(ctx, tokenHash)
	if errors.Is(err, sql.ErrNoRows) {
		cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), errors.New("unknown refresh token"))
		return
	}
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't get refresh token: %w", err))
		return
	}
	if !existing.RevokedAt.Valid {
		cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), errors.New("refresh token expired"))
		return
	}
	if err := cfg.DB.RevokeAllRefreshTokensForUser(ctx, existing.UserID); err != nil {
		// The reuse invariant is "revoke all, then 401"; without the revoke
		// a 401 would claim protection that did not happen.
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't revoke refresh tokens after reuse for user %s: %w", existing.UserID, err))
		return
	}
	cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), errors.New("refresh token reuse detected"))
}

func (cfg *apiConfig) handlerRevoke(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	refreshToken, err := auth.GetBearerToken(r.Header)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Couldn't find token", err)
		return
	}

	err = cfg.DB.RevokeRefreshToken(ctx, auth.HashOpaqueToken(refreshToken))
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't revoke session: %w", err))
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

const forgotPasswordMessage = "If that email is registered, you can reset the password."

func (cfg *apiConfig) handlerForgotPassword(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	type parameters struct {
		Email string `json:"email"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if strings.TrimSpace(params.Email) == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Email is required", nil)
		return
	}

	// Any other value, even one no account can have (NUL, over-long), gets
	// the same 200 as an unknown email.
	user, userFound, ok := cfg.loadUserForPasswordCheck(w, r, ctx, params.Email)
	if !ok {
		return
	}

	// Known and unknown emails take the same path to the response; the
	// token write and the mail for a known user run off that path, so neither
	// timing nor errors reveal whether the account exists.
	if userFound {
		cfg.goBackground(cfg.forgotPasswordJob(r.Context(), user))
	}
	cfg.respondForgotPassword(w)
}

// forgotPasswordWorkTimeout bounds the background token write plus mail.
const forgotPasswordWorkTimeout = 30 * time.Second

// forgotPasswordJob replaces the user's unused reset tokens and mails the
// link. Its context keeps the request's values (request ID, trace span) but
// not its cancellation. Errors are logged, never returned to the client.
func (cfg *apiConfig) forgotPasswordJob(reqCtx context.Context, user database.User) func() {
	return func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(reqCtx), forgotPasswordWorkTimeout)
		defer cancel()
		logFailure := func(msg string, err error) {
			if cfg.Logger != nil {
				cfg.Logger.ErrorContext(ctx, msg, "error", err, "user_id", user.ID, "request_id", requestid.FromContext(ctx))
			}
		}

		rawToken, err := auth.MakeRefreshToken()
		if err != nil {
			logFailure("couldn't create reset token", err)
			return
		}
		if err := cfg.DB.DeleteUnusedPasswordResetTokensForUser(ctx, user.ID); err != nil {
			logFailure("couldn't replace reset token", err)
			return
		}
		if _, err := cfg.DB.CreatePasswordResetToken(ctx, database.CreatePasswordResetTokenParams{
			TokenHash: auth.HashOpaqueToken(rawToken),
			UserID:    user.ID,
			ExpiresAt: time.Now().UTC().Add(time.Hour),
		}); err != nil {
			logFailure("couldn't save reset token", err)
			return
		}
		cfg.sendPasswordResetMail(ctx, user.Email, rawToken)
	}
}

func (cfg *apiConfig) handlerResetPassword(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	type parameters struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	token := strings.TrimSpace(params.Token)
	if token == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Reset token is required", nil)
		return
	}

	if err := auth.ValidatePassword(params.NewPassword); err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}

	// Hash before the transaction to keep it short.
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(params.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't hash new password: %w", err))
		return
	}

	updatedUser, accessToken, refreshToken, err := cfg.replacePasswordTx(ctx, string(hashedPassword), func(q database.Querier) (uuid.UUID, error) {
		consumed, err := q.ConsumePasswordResetToken(ctx, auth.HashOpaqueToken(token))
		if errors.Is(err, sql.ErrNoRows) {
			return uuid.Nil, errResetTokenInvalid
		}
		if err != nil {
			return uuid.Nil, fmt.Errorf("couldn't consume reset token: %w", err)
		}
		return consumed.UserID, nil
	})
	if errors.Is(err, errResetTokenInvalid) {
		cfg.respondWithError(w, r, http.StatusBadRequest, "This reset link is invalid or has expired.", err)
		return
	}
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't reset password: %w", err))
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token"`
		User         User   `json:"user"`
	}{
		Token:        accessToken,
		RefreshToken: refreshToken,
		User:         databaseUserToUser(updatedUser),
	})
}

// errResetTokenInvalid ends the reset transaction for an unknown, used, or
// expired reset token (400, nothing written).
var errResetTokenInvalid = errors.New("invalid or expired password reset token")

// replacePasswordTx runs one transaction: resolve the user (for reset, by
// consuming the token), set the new password hash, revoke every refresh
// token of the user, and create a new session. Any failure rolls back all of
// it, so a consumed token never pairs with the old password and a new
// password never leaves old sessions alive.
func (cfg *apiConfig) replacePasswordTx(ctx context.Context, hashedPassword string, resolveUser func(database.Querier) (uuid.UUID, error)) (database.User, string, string, error) {
	var (
		updated                   database.User
		accessToken, refreshToken string
	)
	err := cfg.withTx(ctx, func(q database.Querier) error {
		userID, err := resolveUser(q)
		if err != nil {
			return err
		}
		updated, err = q.UpdateUserPassword(ctx, database.UpdateUserPasswordParams{
			HashedPassword: hashedPassword,
			ID:             userID,
		})
		if err != nil {
			return fmt.Errorf("couldn't update password: %w", err)
		}
		if err := q.RevokeAllRefreshTokensForUser(ctx, userID); err != nil {
			return fmt.Errorf("couldn't revoke sessions: %w", err)
		}
		accessToken, refreshToken, err = cfg.issueTokensWith(ctx, q, userID)
		return err
	})
	if err != nil {
		return database.User{}, "", "", err
	}
	return updated, accessToken, refreshToken, nil
}

func (cfg *apiConfig) handlerPasswordPolicy(w http.ResponseWriter, r *http.Request) {
	cfg.respondWithJSON(w, http.StatusOK, auth.DefaultPasswordPolicy())
}

func (cfg *apiConfig) respondForgotPassword(w http.ResponseWriter) {
	cfg.respondWithJSON(w, http.StatusOK, struct {
		Message string `json:"message"`
	}{
		Message: forgotPasswordMessage,
	})
}

// issueTokens signs an access token and stores a new refresh token through
// cfg.DB. Use issueTokensWith inside a transaction.
func (cfg *apiConfig) issueTokens(ctx context.Context, userID uuid.UUID) (string, string, error) {
	return cfg.issueTokensWith(ctx, cfg.DB, userID)
}

// issueTokensWith signs an access token and stores a new refresh token
// through q. Signing happens before the insert, so a signing failure inside a
// transaction rolls back with everything else.
func (cfg *apiConfig) issueTokensWith(ctx context.Context, q database.Querier, userID uuid.UUID) (string, string, error) {
	accessToken, err := auth.MakeJWT(userID, cfg.JWTSecret, time.Hour)
	if err != nil {
		return "", "", fmt.Errorf("couldn't create access token: %w", err)
	}

	refreshToken, err := auth.MakeRefreshToken()
	if err != nil {
		return "", "", fmt.Errorf("couldn't create refresh token: %w", err)
	}

	_, err = q.CreateRefreshToken(ctx, database.CreateRefreshTokenParams{
		TokenHash: auth.HashOpaqueToken(refreshToken),
		UserID:    userID,
		ExpiresAt: time.Now().UTC().Add(60 * 24 * time.Hour),
	})
	if err != nil {
		return "", "", fmt.Errorf("couldn't save refresh token: %w", err)
	}

	return accessToken, refreshToken, nil
}

// loadUserForPasswordCheck looks up the account for a typed email, trimmed
// and matched case-insensitively. A value no account can have (see
// lookupEmail) is reported as not found without a query, so callers answer
// it exactly like an unknown email.
func (cfg *apiConfig) loadUserForPasswordCheck(w http.ResponseWriter, r *http.Request, ctx context.Context, rawEmail string) (database.User, bool, bool) {
	email, ok := lookupEmail(rawEmail)
	if !ok {
		return database.User{}, false, true
	}
	user, err := cfg.DB.GetUserByEmail(ctx, email)
	if err == nil {
		return user, true, true
	}
	if errors.Is(err, sql.ErrNoRows) {
		return database.User{}, false, true
	}
	cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't look up user: %w", err))
	return database.User{}, false, false
}

// goBackground runs fn off the request path through cfg.runBackground, or in
// a new goroutine when none is set. fn must use its own context. The job is
// tracked until it returns; see waitBackground.
func (cfg *apiConfig) goBackground(fn func()) {
	cfg.background.Add(1)
	tracked := func() {
		defer cfg.background.Done()
		fn()
	}
	if cfg.runBackground != nil {
		cfg.runBackground(tracked)
		return
	}
	go tracked()
}

// waitBackground blocks until every job started by goBackground has returned,
// or until ctx is done, whichever comes first. It returns ctx.Err() in the
// second case.
func (cfg *apiConfig) waitBackground(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		cfg.background.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
