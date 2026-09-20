package main

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/sla"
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
	cfg.respondWithJSON(w, http.StatusOK, databaseTechnicianStatsToTechnicianStats(stats))
}

func (cfg *apiConfig) handlerAnalyticsOverview(w http.ResponseWriter, r *http.Request, user database.User) {
	if getRoleLevel(user.Role) < getRoleLevel("senior") {
		cfg.respondWithError(w, r, http.StatusForbidden, http.StatusText(http.StatusForbidden), nil)
		return
	}

	rawRange := r.URL.Query().Get("range")
	if _, err := parseAnalyticsRange(rawRange, time.Now(), time.UTC, sql.NullTime{}); err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	loc := loadAnalyticsLocation(ctx, cfg)
	oldest := sql.NullTime{}
	if analyticsRangeID(rawRange) == "all" {
		got, err := cfg.DB.GetOldestTicketCreatedAt(ctx)
		if err == nil && !got.IsZero() {
			oldest = sql.NullTime{Time: got, Valid: true}
		}
	}

	window, err := parseAnalyticsRange(rawRange, time.Now(), loc, oldest)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), err)
		return
	}

	createdRows, err := cfg.DB.CountTicketsCreatedInRange(ctx, database.CountTicketsCreatedInRangeParams{
		Trunc:      window.Trunc,
		Tz:         loc.String(),
		RangeStart: window.Start,
		RangeEnd:   window.End,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch created trend", err)
		return
	}
	resolvedRows, err := cfg.DB.CountTicketsResolvedInRange(ctx, database.CountTicketsResolvedInRangeParams{
		Trunc:      window.Trunc,
		Tz:         loc.String(),
		RangeStart: window.Start,
		RangeEnd:   window.End,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch resolved trend", err)
		return
	}

	buckets := bucketsFor(window)
	created := fillTrend(buckets, countsFromCreated(createdRows))
	resolved := fillTrend(buckets, countsFromResolved(resolvedRows))

	stats, err := cfg.DB.GetTeamStats(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch team stats", err)
		return
	}

	slaStats, err := cfg.DB.GetSLABreachRate(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch SLA stats", err)
		return
	}
	breachPercentage := 0.0
	if slaStats.TotalResolved > 0 {
		breachPercentage = (float64(slaStats.BreachedCount) / float64(slaStats.TotalResolved)) * 100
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
		TotalTickets      int64           `json:"total_tickets"`
		OpenTickets       int64           `json:"open_tickets"`
		ResolvedTickets   int64           `json:"resolved_tickets"`
		InProgressTickets int64           `json:"in_progress_tickets"`
		SLABreachRate     float64         `json:"sla_breach_rate"`
		Workload          []WorkloadRow   `json:"workload"`
		Bottlenecks       []BottleneckRow `json:"bottlenecks"`
		Range             string          `json:"range"`
		Created           []TrendPoint    `json:"created"`
		Resolved          []TrendPoint    `json:"resolved"`
	}

	cfg.respondWithJSON(w, http.StatusOK, analyticsOverviewResponse{
		TotalTickets:      stats.TotalTickets,
		OpenTickets:       stats.OpenTickets,
		ResolvedTickets:   stats.ResolvedTickets,
		InProgressTickets: stats.InProgressTickets,
		SLABreachRate:     breachPercentage,
		Workload:          databaseWorkloadToWorkload(workload),
		Bottlenecks:       databaseBottlenecksToBottlenecks(bottlenecks),
		Range:             window.ID,
		Created:           created,
		Resolved:          resolved,
	})
}

func analyticsRangeID(raw string) string {
	if raw == "" {
		return defaultAnalyticsRange
	}
	return raw
}

func loadAnalyticsLocation(ctx context.Context, cfg *apiConfig) *time.Location {
	tz := sla.DefaultTimezone
	if cfg != nil && cfg.DB != nil {
		if value, err := cfg.DB.GetGlobalSetting(ctx, sla.SettingTimezone); err == nil && value != "" {
			tz = value
		}
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc, err = time.LoadLocation(sla.DefaultTimezone)
		if err != nil {
			return time.FixedZone("Europe/Warsaw", 2*60*60)
		}
	}
	return loc
}

func countsFromCreated(rows []database.CountTicketsCreatedInRangeRow) []trendCount {
	out := make([]trendCount, 0, len(rows))
	for _, row := range rows {
		out = append(out, trendCount{Bucket: row.Bucket, Count: row.TicketCount})
	}
	return out
}

func countsFromResolved(rows []database.CountTicketsResolvedInRangeRow) []trendCount {
	out := make([]trendCount, 0, len(rows))
	for _, row := range rows {
		out = append(out, trendCount{Bucket: row.Bucket, Count: row.TicketCount})
	}
	return out
}
