package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerRoleLimitsUpdate(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	roleName := r.PathValue("role")
	if roleName == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Role is required", nil)
		return
	}

	if getRoleLevel(roleName) == 0 {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Invalid role provided", nil)
		return
	}

	type parameters struct {
		Limit int32 `json:"limit"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if params.Limit < 1 || params.Limit > maxRoleLimit {
		cfg.respondWithError(w, r, http.StatusBadRequest, fmt.Sprintf("Limit must be between 1 and %d", maxRoleLimit), nil)
		return
	}

	setting, err := cfg.DB.UpdateRoleLimit(ctx, database.UpdateRoleLimitParams{
		RoleName:             roleName,
		MaxConcurrentTickets: params.Limit,
	})
	if err != nil {
		// Only staff roles have a role_settings row; a client has no cap.
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusNotFound, "No ticket limit is configured for role "+roleName, err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't update role limit", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseRoleSettingToRoleLimit(setting))
}

func (cfg *apiConfig) handlerRoleLimitsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	limits, err := cfg.DB.GetAllRoleLimits(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch role limits", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseRoleSettingsToRoleLimits(limits))
}
