package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
	"golang.org/x/crypto/bcrypt"
)

func (cfg *apiConfig) handlerUsersCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	type parameters struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if params.Role == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Role is required", nil)
		return
	}

	if getRoleLevel(params.Role) == 0 {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Invalid role provided", nil)
		return
	}

	if !strings.Contains(params.Email, "@") || !strings.Contains(params.Email, ".") {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Invalid email format", nil)
		return
	}

	if err := auth.ValidatePassword(params.Password); err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(params.Password), bcrypt.DefaultCost)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't hash password", err)
		return
	}

	newUser, err := cfg.DB.CreateUser(ctx, database.CreateUserParams{
		Email:          params.Email,
		HashedPassword: string(hashedPassword),
		Role:           params.Role,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't create user", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusCreated, databaseUserToUser(newUser))
}

func (cfg *apiConfig) handlerUsersGet(w http.ResponseWriter, r *http.Request, user database.User) {
	cfg.respondWithJSON(w, http.StatusOK, databaseUserToUser(user))
}

func (cfg *apiConfig) handlerUsersList(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	users, err := cfg.DB.ListUsers(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch users", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseUsersToUsers(users))
}

func (cfg *apiConfig) handlerUsersUpdateRole(w http.ResponseWriter, r *http.Request, actor database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, ok := cfg.parseUUIDParam(w, r, "id", "Invalid user ID")
	if !ok {
		return
	}

	if id == actor.ID {
		cfg.respondWithError(w, r, http.StatusForbidden, http.StatusText(http.StatusForbidden), errors.New("cannot change own role"))
		return
	}

	type parameters struct {
		Role string `json:"role"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if getRoleLevel(params.Role) == 0 {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Invalid role provided", nil)
		return
	}

	updated, err := cfg.DB.UpdateUserRole(ctx, database.UpdateUserRoleParams{
		Role: params.Role,
		ID:   id,
	})
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "User not found", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseUserToUser(updated))
}
