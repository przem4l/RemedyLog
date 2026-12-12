package main

import (
	"context"
	"database/sql"
	"time"
)

const trashRetention = 30 * 24 * time.Hour

func (cfg *apiConfig) runTrashPurgeLoop(ctx context.Context) {
	cfg.purgeExpiredTrash(ctx)
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cfg.purgeExpiredTrash(context.Background())
		}
	}
}

func (cfg *apiConfig) purgeExpiredTrash(ctx context.Context) {
	if cfg.DB == nil {
		return
	}
	cutoff := time.Now().Add(-trashRetention)
	expired, err := cfg.DB.ListExpiredDeletedTickets(ctx, sql.NullTime{Time: cutoff, Valid: true})
	if err != nil {
		if cfg.Logger != nil {
			cfg.Logger.Error("Couldn't list expired trash", "error", err)
		}
		return
	}
	for _, ticket := range expired {
		if err := cfg.hardDeleteTicket(ctx, ticket.ID); err != nil && cfg.Logger != nil {
			cfg.Logger.Error("Couldn't purge trashed ticket", "error", err, "ticket_id", ticket.ID)
		}
	}
}
