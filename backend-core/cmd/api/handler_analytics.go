package main

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerAnalyticsOverview(w http.ResponseWriter, r *http.Request, user database.User) {
	if user.Role != "senior" && user.Role != "admin" {
		respondWithError(w, http.StatusForbidden, "Access denied. Requires senior or admin role.", nil)
		return
	}

	stats, err := cfg.DB.GetTeamStats(r.Context())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch team stats", err)
		return
	}

	respondWithJSON(w, http.StatusOK, stats)
}

func (cfg *apiConfig) handlerAnalyticsTechnician(w http.ResponseWriter, r *http.Request, user database.User) {
	targetID, ok := parseUUIDParam(w, r, "id", "Invalid technician ID")
	if !ok {
		return
	}

	if user.ID != targetID && user.Role != "senior" && user.Role != "admin" {
		respondWithError(w, http.StatusForbidden, "Access denied. Cannot view other technicians' stats.", nil)
		return
	}

	targetNullUUID := uuid.NullUUID{
		UUID:  targetID,
		Valid: true,
	}
	stats, err := cfg.DB.GetTechnicianPerformance(r.Context(), targetNullUUID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch technician stats", err)
		return
	}
	respondWithJSON(w, http.StatusOK, stats)
}
