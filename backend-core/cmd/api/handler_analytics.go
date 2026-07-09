package main

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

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

func (cfg *apiConfig) handlerAnalyticsOverview(w http.ResponseWriter, r *http.Request, user database.User) {
	if user.Role != "senior" && user.Role != "admin" {
		respondWithError(w, http.StatusForbidden, "Only senior staff can view analytics", nil)
		return
	}

	stats, err := cfg.DB.GetTeamStats(r.Context())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch team stats", err)
		return
	}

	sla, err := cfg.DB.GetSLABreachRate(r.Context())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch SLA stats", err)
		return
	}
	breachPercentage := 0.0
	if sla.TotalResolved > 0 {
		breachPercentage = (float64(sla.BreachedCount) / float64(sla.TotalResolved)) * 100
	}

	workload, err := cfg.DB.GetWorkloadDistribution(r.Context())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch workload distribution", err)
		return
	}

	bottlenecks, err := cfg.DB.GetCategoryBottlenecks(r.Context())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch bottlenecks", err)
		return
	}

	respondWithJSON(w, http.StatusOK, map[string]interface{}{
		"total_tickets":       stats.TotalTickets,
		"open_tickets":        stats.OpenTickets,
		"resolved_tickets":    stats.ResolvedTickets,
		"in_progress_tickets": stats.InProgressTickets,
		"sla_breach_rate":     breachPercentage,
		"workload":            workload,
		"bottlenecks":         bottlenecks,
	})
}
