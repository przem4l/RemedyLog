package main

import (
	"net/http"

	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerRoleLimitsUpdate(w http.ResponseWriter, r *http.Request, user database.User) {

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

	if params.Limit < 1 {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Limit must be at least 1", nil)
		return
	}

	setting, err := cfg.DB.UpdateRoleLimit(r.Context(), database.UpdateRoleLimitParams{
		RoleName:             roleName,
		MaxConcurrentTickets: params.Limit,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't update role limit", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, setting)
}

func (cfg *apiConfig) handlerRoleLimitsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	limits, err := cfg.DB.GetAllRoleLimits(r.Context())
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch role limits", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, limits)
}
