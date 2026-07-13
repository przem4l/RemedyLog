package main

import (
	"net/http"

	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerAuditLogsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketID, ok := parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(r.Context(), ticketID)
	if err != nil {
		respondWithError(w, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}

	if !hasTicketAccess(user, ticket) {
		respondWithError(w, http.StatusForbidden, "You don't have access to this ticket's logs", nil)
		return
	}

	logs, err := cfg.DB.GetAuditLogsForTicket(r.Context(), ticketID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch audit logs", err)
		return
	}
	respondWithJSON(w, http.StatusOK, logs)
}
