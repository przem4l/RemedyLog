package main

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerAnalyticsTechnician(w http.ResponseWriter, r *http.Request, user database.User) {
	targetID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid technician ID")
	if !ok {
		return
	}

	if user.ID != targetID && getRoleLevel(user.Role) < getRoleLevel("senior") {
		cfg.respondWithError(w, r, http.StatusForbidden, "Access denied. Cannot view other technicians' stats.", nil)
		return
	}

	targetNullUUID := uuid.NullUUID{
		UUID:  targetID,
		Valid: true,
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	stats, err := cfg.DB.GetTechnicianPerformance(ctx, targetNullUUID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch technician stats", err)
		return
	}
	cfg.respondWithJSON(w, http.StatusOK, stats)
}

func (cfg *apiConfig) handlerAnalyticsOverview(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	stats, err := cfg.DB.GetTeamStats(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch team stats", err)
		return
	}

	sla, err := cfg.DB.GetSLABreachRate(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch SLA stats", err)
		return
	}
	breachPercentage := 0.0
	if sla.TotalResolved > 0 {
		breachPercentage = (float64(sla.BreachedCount) / float64(sla.TotalResolved)) * 100
	}

	workload, err := cfg.DB.GetWorkloadDistribution(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch workload distribution", err)
		return
	}

	bottlenecks, err := cfg.DB.GetCategoryBottlenecks(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch bottlenecks", err)
		return
	}

	type analyticsOverviewResponse struct {
		TotalTickets      int64                                 `json:"total_tickets"`
		OpenTickets       int64                                 `json:"open_tickets"`
		ResolvedTickets   int64                                 `json:"resolved_tickets"`
		InProgressTickets int64                                 `json:"in_progress_tickets"`
		SLABreachRate     float64                               `json:"sla_breach_rate"`
		Workload          []database.GetWorkloadDistributionRow `json:"workload"`
		Bottlenecks       []database.GetCategoryBottlenecksRow  `json:"bottlenecks"`
	}

	cfg.respondWithJSON(w, http.StatusOK, analyticsOverviewResponse{
		TotalTickets:      stats.TotalTickets,
		OpenTickets:       stats.OpenTickets,
		ResolvedTickets:   stats.ResolvedTickets,
		InProgressTickets: stats.InProgressTickets,
		SLABreachRate:     breachPercentage,
		Workload:          workload,
		Bottlenecks:       bottlenecks,
	})

}
