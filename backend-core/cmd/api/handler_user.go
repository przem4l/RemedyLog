package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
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

	email, err := normalizeEmail(params.Email)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Invalid email format", err)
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

	// CreateUser inserts nothing (sql.ErrNoRows) when an account with the
	// same email in any letter case exists.
	newUser, err := cfg.DB.CreateUser(ctx, database.CreateUserParams{
		Email:          email,
		HashedPassword: string(hashedPassword),
		Role:           params.Role,
	})
	if err != nil {
		var pqErr *pq.Error
		if errors.Is(err, sql.ErrNoRows) || (errors.As(err, &pqErr) && pqErr.Code == pqUniqueViolation) {
			cfg.respondWithError(w, r, http.StatusConflict, "A user with this email already exists", err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't create user", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusCreated, databaseUserToUser(newUser))
}

var errUserHasActiveTickets = errors.New("user still has active tickets")

// pqUniqueViolation is the Postgres SQLSTATE for unique_violation.
const pqUniqueViolation = "23505"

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

	// Demotion to a non-staff role locks the user row, the same row every
	// assignment path locks, so no ticket can be assigned between the count
	// and the update.
	var updated database.User
	err := cfg.withTx(ctx, func(q database.Querier) error {
		current, txErr := q.LockUserForUpdate(ctx, id)
		if txErr != nil {
			return txErr
		}
		if isStaffRole(current.Role) && !isStaffRole(params.Role) {
			active, txErr := q.GetActiveTicketsCount(ctx, uuid.NullUUID{UUID: id, Valid: true})
			if txErr != nil {
				return txErr
			}
			if active > 0 {
				return errUserHasActiveTickets
			}
		}
		updated, txErr = q.UpdateUserRole(ctx, database.UpdateUserRoleParams{
			Role: params.Role,
			ID:   id,
		})
		return txErr
	})
	if err != nil {
		if errors.Is(err, errUserHasActiveTickets) {
			cfg.respondWithError(w, r, http.StatusConflict, "User still has active tickets", err)
			return
		}
		cfg.respondNotFoundOrInternal(w, r, "User not found", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseUserToUser(updated))
}
