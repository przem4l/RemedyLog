package main

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerAuditLogsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketIDStr := r.PathValue("id")
	ticketID, err := uuid.Parse(ticketIDStr)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid ticket ID", err)
		return
	}

	logs, err := cfg.DB.GetAuditLogsForTicket(r.Context(), ticketID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch audit logs", err)
		return
	}
	respondWithJSON(w, http.StatusOK, logs)
}
