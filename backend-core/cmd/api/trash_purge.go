package main

import (
	"context"
	"database/sql"
	"time"
)

const trashRetention = 30 * 24 * time.Hour

const trashPurgeInterval = time.Hour

// trashPurgePassTimeout bounds one purge pass, below trashPurgeInterval, so
// a hung database or object store call cannot hold the purge lock and its
// connection forever.
const trashPurgePassTimeout = 10 * time.Minute

// startTrashPurgeLoop runs the purge loop in a goroutine on a child of ctx.
// The returned stop cancels the loop and waits for it to exit until waitCtx
// ends, returning waitCtx's error if it is still running then. run calls
// stop before it returns, so the database closes after the loop is done.
func (cfg *apiConfig) startTrashPurgeLoop(ctx context.Context) (stop func(waitCtx context.Context) error) {
	loopCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		cfg.runTrashPurgeLoop(loopCtx)
	}()
	return func(waitCtx context.Context) error {
		cancel()
		// A loop that has already exited is a clean stop even if waitCtx
		// has expired; select would pick between ready cases at random.
		select {
		case <-done:
			return nil
		default:
		}
		select {
		case <-done:
			return nil
		case <-waitCtx.Done():
			return waitCtx.Err()
		}
	}
}

func (cfg *apiConfig) runTrashPurgeLoop(ctx context.Context) {
	cfg.runTrashPurgeEvery(ctx, trashPurgeInterval)
}

func (cfg *apiConfig) runTrashPurgeEvery(ctx context.Context, interval time.Duration) {
	cfg.purgeExpiredTrash(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cfg.purgeExpiredTrash(ctx)
		}
	}
}

// purgeExpiredTrash permanently deletes tickets trashed more than
// trashRetention ago. With lockDB set, only the replica that holds the
// trash purge advisory lock runs; the others skip this run. The pass ends
// after trashPurgePassTimeout at the latest, and it stops between tickets
// once ctx ends.
func (cfg *apiConfig) purgeExpiredTrash(ctx context.Context) {
	if cfg.DB == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, trashPurgePassTimeout)
	defer cancel()
	if cfg.lockDB != nil {
		unlock, acquired, err := tryAdvisoryLock(ctx, cfg.lockDB, advisoryLockTrashPurge)
		if err != nil {
			if cfg.Logger != nil {
				cfg.Logger.Error("Couldn't take the trash purge lock", "error", err)
			}
			return
		}
		if !acquired {
			if cfg.Logger != nil {
				cfg.Logger.Debug("trash purge skipped: another replica is purging")
			}
			return
		}
		defer unlock()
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
		if ctx.Err() != nil {
			return
		}
		if err := cfg.hardDeleteTicket(ctx, ticket.ID); err != nil && cfg.Logger != nil {
			cfg.Logger.Error("Couldn't purge trashed ticket", "error", err, "ticket_id", ticket.ID)
		}
	}
}
