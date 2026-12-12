package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/sla"
)

func (cfg *apiConfig) loadBusinessHours(ctx context.Context) (sla.Config, error) {
	start, end, days, timezone, err := cfg.businessHoursValues(ctx)
	if err != nil {
		return sla.Config{}, err
	}
	return sla.ParseConfig(start, end, days, timezone)
}

func (cfg *apiConfig) businessHoursValues(ctx context.Context) (start, end, days, timezone string, err error) {
	rows, err := cfg.DB.GetBusinessHoursSettings(ctx)
	if err != nil {
		return "", "", "", "", fmt.Errorf("load business hours: %w", err)
	}
	vals := make(map[string]string, 4)
	for _, row := range rows {
		vals[row.Key] = row.Value
	}
	return vals[sla.SettingStart], vals[sla.SettingEnd], vals[sla.SettingDays], vals[sla.SettingTimezone], nil
}

func (cfg *apiConfig) computeSLADeadline(ctx context.Context, from time.Time, hours int32) (time.Time, error) {
	bh, err := cfg.loadBusinessHours(ctx)
	if err != nil {
		return time.Time{}, err
	}
	return sla.AddBusinessDuration(from, time.Duration(hours)*time.Hour, bh), nil
}

func (cfg *apiConfig) deadlineAfterSuspend(ctx context.Context, ticket database.Ticket, resumedAt time.Time) (sql.NullTime, error) {
	if !ticket.SlaDeadline.Valid {
		return sql.NullTime{}, nil
	}
	if !ticket.IsSuspended || !ticket.SuspendedAt.Valid {
		return ticket.SlaDeadline, nil
	}

	bh, err := cfg.loadBusinessHours(ctx)
	if err != nil {
		return sql.NullTime{}, err
	}
	newDeadline := sla.ExtendDeadlineAfterPause(
		ticket.SlaDeadline.Time,
		ticket.SuspendedAt.Time,
		resumedAt,
		bh,
	)
	return sql.NullTime{Time: newDeadline, Valid: true}, nil
}

func (cfg *apiConfig) extendSLAIfSuspended(ctx context.Context, q database.Querier, ticketID uuid.UUID, resumedAt time.Time) (sql.NullTime, error) {
	ticket, err := q.GetTicketById(ctx, ticketID)
	if err != nil {
		return sql.NullTime{}, err
	}
	return cfg.deadlineAfterSuspend(ctx, ticket, resumedAt)
}

func canonicalSLAPriority(priority string) string {
	switch priority {
	case "low", ticketPriorityLow:
		return ticketPriorityLow
	case "medium", ticketPriorityMedium:
		return ticketPriorityMedium
	case "high", ticketPriorityHigh:
		return ticketPriorityHigh
	case "critical", ticketPriorityCritical:
		return ticketPriorityCritical
	default:
		return ""
	}
}
