package main

import (
	"context"
	"database/sql"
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

	if params.DeadlineHours < 1 {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Deadline hours must be at least 1", nil)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	setting, err := cfg.DB.UpdateSLAHours(ctx, database.UpdateSLAHoursParams{
		PriorityLevel: priority,
		DeadlineHours: params.DeadlineHours,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't update SLA setting", err)
		return
	}

	if err := cfg.recalculateUnassignedTicketSLAs(ctx, priority, params.DeadlineHours); err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Updated SLA but couldn't recalculate pending tickets", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, setting)
}

func (cfg *apiConfig) recalculateUnassignedTicketSLAs(ctx context.Context, priority string, hours int32) error {
	bh, err := cfg.loadBusinessHours(ctx)
	if err != nil {
		return err
	}

	tickets, err := cfg.DB.ListUnassignedActiveTicketsByPriority(ctx, priority)
	if err != nil {
		return err
	}

	for _, ticket := range tickets {
		deadline := sla.AddBusinessDuration(ticket.CreatedAt, time.Duration(hours)*time.Hour, bh)
		if err := cfg.DB.UpdateTicketSLADeadline(ctx, database.UpdateTicketSLADeadlineParams{
			ID:          ticket.ID,
			SlaDeadline: sql.NullTime{Time: deadline, Valid: true},
		}); err != nil {
			return err
		}
	}
	return nil
}
