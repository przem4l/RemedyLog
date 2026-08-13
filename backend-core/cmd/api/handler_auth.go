package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
	"golang.org/x/crypto/bcrypt"
)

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

	user, err := cfg.DB.GetUserByEmail(ctx, params.Email)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusUnauthorized, "Incorrect email or password", errors.New("invalid email or password"))
		return
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.HashedPassword), []byte(params.Password))
	if err != nil {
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

	user, err := cfg.DB.GetUserByEmail(ctx, params.Email)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusUnauthorized, "Incorrect email or password", errors.New("invalid email or password"))
		return
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.HashedPassword), []byte(params.OldPassword))
	if err != nil {
		cfg.respondWithError(w, r, http.StatusUnauthorized, "Incorrect email or password", errors.New("invalid old password"))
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

	stored, err := cfg.DB.GetRefreshToken(ctx, refreshToken)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("couldn't get refresh token: %w", err))
		return
	}

	if stored.RevokedAt.Valid {
		if err := cfg.DB.RevokeAllRefreshTokensForUser(ctx, stored.UserID); err != nil {
			cfg.Logger.Warn("Failed to revoke refresh tokens after reuse", "error", err, "user_id", stored.UserID)
		}
		cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), errors.New("refresh token reuse detected"))
		return
	}

	if time.Now().After(stored.ExpiresAt) {
		cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), errors.New("refresh token expired"))
		return
	}

	user, err := cfg.DB.GetUserById(ctx, stored.UserID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("couldn't get user for refresh token: %w", err))
		return
	}

	if err := cfg.DB.RevokeRefreshToken(ctx, refreshToken); err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't rotate refresh token: %w", err))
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
