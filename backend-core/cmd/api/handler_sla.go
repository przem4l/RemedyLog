package main

import (
	"encoding/json"
	"github.com/przem4l/remedylog/internal/database"
	"net/http"
)

type parametersUpdateSLA struct {
	DeadlineHours int32 `json:"deadline_hours"`
}

func (cfg *apiConfig) handlerUpdateSLA(w http.ResponseWriter, r *http.Request, user database.User) {
	priorityLevel := r.PathValue("priority")
	if priorityLevel == "" {
		respondWithError(w, http.StatusBadRequest, "Priority level is required", nil)
		return
	}

	decoder := json.NewDecoder(r.Body)
	params := parametersUpdateSLA{}
	err := decoder.Decode(&params)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON payload", err)
		return
	}

	setting, err := cfg.DB.UpdateSLAHours(r.Context(), database.UpdateSLAHoursParams{
		PriorityLevel: priorityLevel,
		DeadlineHours: params.DeadlineHours,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't update SLA setting", err)
		return
	}

	err = cfg.DB.UpdateUnassignedTicketSLAs(r.Context(), database.UpdateUnassignedTicketSLAsParams{
		Hours:    params.DeadlineHours,
		Priority: priorityLevel,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Updated SLA but couldn't recalculate pending tickets", err)
		return
	}

	respondWithJSON(w, http.StatusOK, setting)
}
