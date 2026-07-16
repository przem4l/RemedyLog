package main

import (
	"encoding/json"
	"net/http"

	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerRoleLimitsUpdate(w http.ResponseWriter, r *http.Request, user database.User) {
	if user.Role != "admin" {
		respondWithError(w, http.StatusForbidden, "Only admin can update role limits", nil)
		return
	}

	roleName := r.PathValue("role")
	if roleName == "" {
		respondWithError(w, http.StatusBadRequest, "Role is required", nil)
		return
	}

	type parameters struct {
		Limit int32 `json:"limit"`
	}

	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON", err)
		return
	}

	if params.Limit < 1 {
		respondWithError(w, http.StatusBadRequest, "Limit must be at least 1", nil)
		return
	}

	setting, err := cfg.DB.UpdateRoleLimit(r.Context(), database.UpdateRoleLimitParams{
		RoleName:             roleName,
		MaxConcurrentTickets: params.Limit,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't update role limit", err)
		return
	}

	respondWithJSON(w, http.StatusOK, setting)
}

func (cfg *apiConfig) handlerRoleLimitsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	limits, err := cfg.DB.GetAllRoleLimits(r.Context())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch role limits", err)
		return
	}

	respondWithJSON(w, http.StatusOK, limits)
}
