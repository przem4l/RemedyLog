package main

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) audit(ctx context.Context, ticketID, userID uuid.UUID, action string) {
	_, err := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
		TicketID: ticketID,
		UserID:   userID,
		Action:   action,
	})
	if err != nil {
		logger := cfg.Logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.Warn("Failed to create audit log", "error", err, "ticket_id", ticketID, "action", action)
	}
}
