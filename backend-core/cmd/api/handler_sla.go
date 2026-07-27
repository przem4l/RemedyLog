package main

import (
	"net/http"
	"strings"

	"github.com/przem4l/remedylog/internal/database"
)

type parametersUpdateSLA struct {
	DeadlineHours int32 `json:"deadline_hours"`
}

func (cfg *apiConfig) handlerUpdateSLA(w http.ResponseWriter, r *http.Request, user database.User) {
	priorityLevel := r.PathValue("priority")
	if priorityLevel == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Priority level is required", nil)
		return
	}

	priorityLower := strings.ToLower(priorityLevel)
	if priorityLower != "low" && priorityLower != "medium" && priorityLower != "high" && priorityLower != "critical" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Invalid priority level", nil)
		return
	}

	params := parametersUpdateSLA{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if params.DeadlineHours < 1 {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Deadline hours must be at least 1", nil)
		return
	}

	setting, err := cfg.DB.UpdateSLAHours(r.Context(), database.UpdateSLAHoursParams{
		PriorityLevel: priorityLower,
		DeadlineHours: params.DeadlineHours,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't update SLA setting", err)
		return
	}

	err = cfg.DB.UpdateUnassignedTicketSLAs(r.Context(), database.UpdateUnassignedTicketSLAsParams{
		Hours:    params.DeadlineHours,
		Priority: priorityLower,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Updated SLA but couldn't recalculate pending tickets", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, setting)
}
