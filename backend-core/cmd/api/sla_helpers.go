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
	start, err := cfg.DB.GetGlobalSetting(ctx, sla.SettingStart)
	if err != nil && err != sql.ErrNoRows {
		return sla.Config{}, fmt.Errorf("load %s: %w", sla.SettingStart, err)
	}
	end, err := cfg.DB.GetGlobalSetting(ctx, sla.SettingEnd)
	if err != nil && err != sql.ErrNoRows {
		return sla.Config{}, fmt.Errorf("load %s: %w", sla.SettingEnd, err)
	}
	days, err := cfg.DB.GetGlobalSetting(ctx, sla.SettingDays)
	if err != nil && err != sql.ErrNoRows {
		return sla.Config{}, fmt.Errorf("load %s: %w", sla.SettingDays, err)
	}
	timezone, err := cfg.DB.GetGlobalSetting(ctx, sla.SettingTimezone)
	if err != nil && err != sql.ErrNoRows {
		return sla.Config{}, fmt.Errorf("load %s: %w", sla.SettingTimezone, err)
	}

	return sla.ParseConfig(start, end, days, timezone)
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
	case "low", "Low":
		return "Low"
	case "medium", "Medium":
		return "Medium"
	case "high", "High":
		return "High"
	case "critical", "Critical":
		return "Critical"
	default:
		return ""
	}
}
