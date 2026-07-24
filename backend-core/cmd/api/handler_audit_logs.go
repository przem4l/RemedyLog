package main

import (
	"net/http"

	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerAuditLogsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(r.Context(), ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}

	if !hasTicketAccess(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You don't have access to this ticket's logs", nil)
		return
	}

	logs, err := cfg.DB.GetAuditLogsForTicket(r.Context(), ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch audit logs", err)
		return
	}
	cfg.respondWithJSON(w, http.StatusOK, logs)
}
