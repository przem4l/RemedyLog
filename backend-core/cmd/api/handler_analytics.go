package main

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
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

	rawRange := r.URL.Query().Get("range")
	if _, err := parseAnalyticsRange(rawRange, time.Now(), time.UTC, sql.NullTime{}); err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), err)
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

	trend, err := cfg.loadAnalyticsTrend(ctx, rawRange, targetNullUUID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch technician trend", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, technicianAnalyticsResponse{
		TechnicianStats: databaseTechnicianStatsToTechnicianStats(stats),
		Range:           trend.Range,
		Created:         trend.Created,
		Resolved:        trend.Resolved,
		Bottlenecks:     trend.Bottlenecks,
	})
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

	trend, err := cfg.loadAnalyticsTrend(ctx, rawRange, uuid.NullUUID{})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch created trend", err)
		return
	}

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

	slaByAssignee, err := cfg.DB.GetAssigneeSlaStats(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch assignee SLA stats", err)
		return
	}

	inboxCounts, err := cfg.DB.GetInboxPriorityCounts(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch inbox stats", err)
		return
	}

	inboxOldest, err := cfg.DB.GetOldestInboxTickets(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch inbox tickets", err)
		return
	}

	type analyticsOverviewResponse struct {
		TotalTickets      int64            `json:"total_tickets"`
		OpenTickets       int64            `json:"open_tickets"`
		ResolvedTickets   int64            `json:"resolved_tickets"`
		InProgressTickets int64            `json:"in_progress_tickets"`
		SLABreachRate     float64          `json:"sla_breach_rate"`
		Workload          []WorkloadRow    `json:"workload"`
		SlaByAssignee     []SlaAssigneeRow `json:"sla_by_assignee"`
		Inbox             InboxSnapshot    `json:"inbox"`
		Bottlenecks       []BottleneckRow  `json:"bottlenecks"`
		Range             string           `json:"range"`
		Created           []TrendPoint     `json:"created"`
		Resolved          []TrendPoint     `json:"resolved"`
	}

	cfg.respondWithJSON(w, http.StatusOK, analyticsOverviewResponse{
		TotalTickets:      stats.TotalTickets,
		OpenTickets:       stats.OpenTickets,
		ResolvedTickets:   stats.ResolvedTickets,
		InProgressTickets: stats.InProgressTickets,
		SLABreachRate:     breachPercentage,
		Workload:          databaseWorkloadToWorkload(workload),
		SlaByAssignee:     databaseSlaAssigneeToSlaAssignee(slaByAssignee),
		Inbox:             databaseInboxSnapshot(inboxCounts, inboxOldest),
		Bottlenecks:       trend.Bottlenecks,
		Range:             trend.Range,
		Created:           trend.Created,
		Resolved:          trend.Resolved,
	})
}

type analyticsTrend struct {
	Range       string
	Created     []TrendPoint
	Resolved    []TrendPoint
	Bottlenecks []BottleneckRow
}

func (cfg *apiConfig) loadAnalyticsTrend(ctx context.Context, rawRange string, assignee uuid.NullUUID) (analyticsTrend, error) {
	loc := loadAnalyticsLocation(ctx, cfg)
	oldest := sql.NullTime{}
	if analyticsRangeID(rawRange) == "all" {
		got, err := cfg.DB.GetOldestTicketCreatedAt(ctx, assignee)
		if err == nil && !got.IsZero() {
			oldest = sql.NullTime{Time: got, Valid: true}
		}
	}

	window, err := parseAnalyticsRange(rawRange, time.Now(), loc, oldest)
	if err != nil {
		return analyticsTrend{}, err
	}

	createdRows, err := cfg.DB.CountTicketsCreatedInRange(ctx, database.CountTicketsCreatedInRangeParams{
		Trunc:      window.Trunc,
		Tz:         loc.String(),
		RangeStart: window.Start,
		RangeEnd:   window.End,
		AssigneeID: assignee,
	})
	if err != nil {
		return analyticsTrend{}, err
	}
	resolvedRows, err := cfg.DB.CountTicketsResolvedInRange(ctx, database.CountTicketsResolvedInRangeParams{
		Trunc:      window.Trunc,
		Tz:         loc.String(),
		RangeStart: window.Start,
		RangeEnd:   window.End,
		AssigneeID: assignee,
	})
	if err != nil {
		return analyticsTrend{}, err
	}

	bottlenecks, err := cfg.DB.GetCategoryBottlenecks(ctx, database.GetCategoryBottlenecksParams{
		RangeStart: window.Start,
		RangeEnd:   window.End,
		AssigneeID: assignee,
	})
	if err != nil {
		return analyticsTrend{}, err
	}

	buckets := bucketsFor(window)
	return analyticsTrend{
		Range:       window.ID,
		Created:     fillTrend(buckets, countsFromCreated(createdRows)),
		Resolved:    fillTrend(buckets, countsFromResolved(resolvedRows)),
		Bottlenecks: databaseBottlenecksToBottlenecks(bottlenecks),
	}, nil
}

func analyticsRangeID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultAnalyticsRange
	}
	return raw
}

func loadAnalyticsLocation(ctx context.Context, cfg *apiConfig) *time.Location {
	tz := sla.DefaultTimezone
	if cfg != nil && cfg.DB != nil {
		if value, err := cfg.DB.GetGlobalSetting(ctx, sla.SettingTimezone); err == nil && strings.TrimSpace(value) != "" {
			tz = strings.TrimSpace(value)
		}
	}
	// An invalid stored value (including "Local", written before settings
	// were validated) falls back to the default zone, and so does a name
	// Go loads but Postgres AT TIME ZONE does not know (US/Eastern on the
	// Debian postgres image), which would fail the trend queries.
	loc, err := sla.LoadTimezone(tz)
	if err == nil && tz != sla.DefaultTimezone && cfg != nil && cfg.DB != nil {
		if known, dbErr := cfg.DB.TimezoneExists(ctx, tz); dbErr != nil || !known {
			loc = nil
		}
	}
	if err != nil || loc == nil {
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
