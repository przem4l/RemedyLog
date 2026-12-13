package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/sla"
)

func (cfg *apiConfig) handlerUpdateSLA(w http.ResponseWriter, r *http.Request, user database.User) {
	priorityLevel := r.PathValue("priority")
	if priorityLevel == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Priority level is required", nil)
		return
	}

	priority := canonicalSLAPriority(strings.TrimSpace(priorityLevel))
	if priority == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Invalid priority level", nil)
		return
	}

	type parameters struct {
		DeadlineHours int32 `json:"deadline_hours"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if params.DeadlineHours < 1 || params.DeadlineHours > maxSLADeadlineHours {
		cfg.respondWithError(w, r, http.StatusBadRequest, fmt.Sprintf("Deadline hours must be between 1 and %d", maxSLADeadlineHours), nil)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	bh, err := cfg.loadBusinessHours(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't load business hours", err)
		return
	}

	var setting database.SlaSetting
	err = cfg.withTx(ctx, func(q database.Querier) error {
		var txErr error
		setting, txErr = q.UpdateSLAHours(ctx, database.UpdateSLAHoursParams{
			PriorityLevel: priority,
			DeadlineHours: params.DeadlineHours,
		})
		if txErr != nil {
			return txErr
		}
		return recalculateUnassignedTicketSLAs(ctx, q, bh, priority, params.DeadlineHours)
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusNotFound, "No SLA setting exists for priority "+priority, err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't update SLA setting", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseSLASettingToSLASetting(setting))
}

func (cfg *apiConfig) handlerGetSLASettings(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	settings, err := cfg.DB.GetAllSLASettings(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch SLA settings", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseSLASettingsToSLASettings(settings))
}

func recalculateUnassignedTicketSLAs(ctx context.Context, q database.Querier, bh sla.Config, priority string, hours int32) error {
	tickets, err := q.ListUnassignedActiveTicketsByPriority(ctx, priority)
	if err != nil {
		return err
	}

	for _, ticket := range tickets {
		deadline := sla.AddBusinessDuration(ticket.CreatedAt, time.Duration(hours)*time.Hour, bh)
		if err := q.UpdateTicketSLADeadline(ctx, database.UpdateTicketSLADeadlineParams{
			ID:          ticket.ID,
			SlaDeadline: sql.NullTime{Time: deadline, Valid: true},
		}); err != nil {
			return err
		}
	}
	return nil
}
