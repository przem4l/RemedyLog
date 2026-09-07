package main

import (
	"context"
	"net/http"
	"time"

	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerAuditLogsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	if _, ok := cfg.loadTicketWithAccess(w, r, ctx, user, ticketID); !ok {
		return
	}

	logs, err := cfg.DB.GetAuditLogsForTicket(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch audit logs", err)
		return
	}
	cfg.respondWithJSON(w, http.StatusOK, databaseAuditLogsToAuditLogs(logs))
}
