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
	"golang.org/x/crypto/bcrypt"
)

// dummyPasswordHash is used when the email is unknown so bcrypt still runs (timing).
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

	updatedUser, err := cfg.DB.UpdateUserPassword(ctx, database.UpdateUserPasswordParams{
		HashedPassword: string(hashedPassword),
		ID:             user.ID,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't update password: %w", err))
		return
	}

	if err := cfg.DB.RevokeAllRefreshTokensForUser(ctx, updatedUser.ID); err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't revoke sessions: %w", err))
		return
	}

	accessToken, refreshToken, err := cfg.issueTokens(ctx, updatedUser.ID)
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
		User:         databaseUserToUser(updatedUser),
	})

}

func (cfg *apiConfig) handlerRefresh(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	refreshToken, err := auth.GetBearerToken(r.Header)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Couldn't find token", err)
		return
	}

	claimed, err := cfg.DB.ClaimRefreshToken(ctx, refreshToken)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("couldn't claim refresh token: %w", err))
			return
		}

		existing, getErr := cfg.DB.GetRefreshToken(ctx, refreshToken)
		if getErr != nil {
			cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("couldn't get refresh token: %w", getErr))
			return
		}
		if existing.RevokedAt.Valid {
			if err := cfg.DB.RevokeAllRefreshTokensForUser(ctx, existing.UserID); err != nil {
				cfg.Logger.Warn("Failed to revoke refresh tokens after reuse", "error", err, "user_id", existing.UserID)
			}
			cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), errors.New("refresh token reuse detected"))
			return
		}
		cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), errors.New("refresh token expired or already used"))
		return
	}

	user, err := cfg.DB.GetUserById(ctx, claimed.UserID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("couldn't get user for refresh token: %w", err))
		return
	}

	accessToken, newRefreshToken, err := cfg.issueTokens(ctx, user.ID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't create session: %w", err))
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

func (cfg *apiConfig) handlerRevoke(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	refreshToken, err := auth.GetBearerToken(r.Header)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Couldn't find token", err)
		return
	}

	err = cfg.DB.RevokeRefreshToken(ctx, refreshToken)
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

	email := strings.TrimSpace(params.Email)
	if email == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Email is required", nil)
		return
	}

	user, userFound, ok := cfg.loadUserForPasswordCheck(w, r, ctx, email)
	if !ok {
		return
	}

	if !userFound {
		_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte("timing"))
		cfg.respondForgotPassword(w)
		return
	}

	rawToken, err := auth.MakeRefreshToken()
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't create reset token: %w", err))
		return
	}

	if err := cfg.DB.DeleteUnusedPasswordResetTokensForUser(ctx, user.ID); err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't replace reset token: %w", err))
		return
	}

	_, err = cfg.DB.CreatePasswordResetToken(ctx, database.CreatePasswordResetTokenParams{
		TokenHash: auth.HashOpaqueToken(rawToken),
		UserID:    user.ID,
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't save reset token: %w", err))
		return
	}

	cfg.sendPasswordResetMail(ctx, user.Email, rawToken)
	cfg.respondForgotPassword(w)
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

	consumed, err := cfg.DB.ConsumePasswordResetToken(ctx, auth.HashOpaqueToken(token))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusBadRequest, "This reset link is invalid or has expired.", errors.New("invalid or expired password reset token"))
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't consume reset token: %w", err))
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(params.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't hash new password: %w", err))
		return
	}

	updatedUser, err := cfg.DB.UpdateUserPassword(ctx, database.UpdateUserPasswordParams{
		HashedPassword: string(hashedPassword),
		ID:             consumed.UserID,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't update password: %w", err))
		return
	}

	if err := cfg.DB.RevokeAllRefreshTokensForUser(ctx, updatedUser.ID); err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't revoke sessions: %w", err))
		return
	}

	accessToken, refreshToken, err := cfg.issueTokens(ctx, updatedUser.ID)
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
		User:         databaseUserToUser(updatedUser),
	})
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

func (cfg *apiConfig) issueTokens(ctx context.Context, userID uuid.UUID) (string, string, error) {
	accessToken, err := auth.MakeJWT(userID, cfg.JWTSecret, time.Hour)
	if err != nil {
		return "", "", fmt.Errorf("couldn't create access token: %w", err)
	}

	refreshToken, err := auth.MakeRefreshToken()
	if err != nil {
		return "", "", fmt.Errorf("couldn't create refresh token: %w", err)
	}

	_, err = cfg.DB.CreateRefreshToken(ctx, database.CreateRefreshTokenParams{
		Token:     refreshToken,
		UserID:    userID,
		ExpiresAt: time.Now().UTC().Add(60 * 24 * time.Hour),
	})
	if err != nil {
		return "", "", fmt.Errorf("couldn't save refresh token: %w", err)
	}

	return accessToken, refreshToken, nil
}

func (cfg *apiConfig) loadUserForPasswordCheck(w http.ResponseWriter, r *http.Request, ctx context.Context, email string) (database.User, bool, bool) {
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
