package main

import (
	"encoding/json"
	"net/http"

	"github.com/przem4l/remedylog/internal/database"
	"golang.org/x/crypto/bcrypt"
)

func (cfg *apiConfig) handlerLogin(w http.ResponseWriter, r *http.Request) {
	type parameters struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON payload", err)
		return
	}

	user, err := cfg.DB.GetUserByEmail(r.Context(), params.Email)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "Invalid email or password", nil)
		return
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.HashedPassword), []byte(params.Password))
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "Invalid email or password", nil)
		return
	}

	if user.RequiresPasswordChange {
		respondWithError(w, http.StatusForbidden, "PASSWORD_CHANGE_REQUIRED", nil)
		return
	}

	respondWithJSON(w, http.StatusOK, struct {
		ApiKey string `json:"api_key"`
		User   User   `json:"user"`
	}{
		ApiKey: user.ApiKey,
		User:   databaseUserToUser(user),
	})
}

func (cfg *apiConfig) handlerChangeInitialPassword(w http.ResponseWriter, r *http.Request) {
	type parameters struct {
		Email       string `json:"email"`
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}

	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON payload", err)
		return
	}

	user, err := cfg.DB.GetUserByEmail(r.Context(), params.Email)
	if err != nil {
		respondWithError(w, http.StatusNotFound, "User not found", nil)
		return
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.HashedPassword), []byte(params.OldPassword))
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "Invalid old password", nil)
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(params.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't hash new password", err)
		return
	}

	updatedUser, err := cfg.DB.UpdateUserPassword(r.Context(), database.UpdateUserPasswordParams{
		HashedPassword: string(hashedPassword),
		ID:             user.ID,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't update password", err)
		return
	}

	respondWithJSON(w, http.StatusOK, struct {
		ApiKey string `json:"api_key"`
		User   User   `json:"user"`
	}{
		ApiKey: updatedUser.ApiKey,
		User:   databaseUserToUser(updatedUser),
	})
}
