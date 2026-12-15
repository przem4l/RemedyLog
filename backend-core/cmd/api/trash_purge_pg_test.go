package main

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

// purgeReplica is one API replica's view of the database for the purge
// test. ListExpiredDeletedTickets holds until the other replica has listed
// too or has returned, so the two purges overlap in time.
type purgeReplica struct {
	database.Querier
	listed  chan struct{}
	other   *purgeReplica
	done    chan struct{}
	deletes atomic.Int64
}

func (p *purgeReplica) ListExpiredDeletedTickets(ctx context.Context, cutoff sql.NullTime) ([]database.Ticket, error) {
	rows, err := p.Querier.ListExpiredDeletedTickets(ctx, cutoff)
	close(p.listed)
	select {
	case <-p.other.listed:
	case <-p.other.done:
	case <-time.After(10 * time.Second):
	}
	return rows, err
}

func (p *purgeReplica) DeleteTicket(ctx context.Context, id uuid.UUID) (int64, error) {
	p.deletes.Add(1)
	return p.Querier.DeleteTicket(ctx, id)
}

// TestTrashPurgeRunsOnOneReplicaPG: two replicas purge at the same time;
// only one of them lists and deletes the expired tickets, the other skips
// the run.
func TestTrashPurgeRunsOnOneReplicaPG(t *testing.T) {
	e := newPGEnv(t)
	client := e.user("client")
	var expired []uuid.UUID
	for range 3 {
		tk := e.ticket(ticketSpec{owner: client.ID, trashed: true})
		if _, err := e.db.Exec(`UPDATE tickets SET deleted_at = NOW() - INTERVAL '31 days' WHERE id = $1`, tk.ID); err != nil {
			t.Fatalf("age trash: %v", err)
		}
		expired = append(expired, tk.ID)
	}

	a := &purgeReplica{Querier: e.q, listed: make(chan struct{}), done: make(chan struct{})}
	b := &purgeReplica{Querier: e.q, listed: make(chan struct{}), done: make(chan struct{})}
	a.other, b.other = b, a
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, r := range []*purgeReplica{a, b} {
		cfg := &apiConfig{DB: r, lockDB: e.db, Logger: logger}
		wg.Go(func() {
			defer close(r.done)
			<-start
			cfg.purgeExpiredTrash(context.Background())
		})
	}
	close(start)
	wg.Wait()

	listedBoth := isClosed(a.listed) && isClosed(b.listed)
	if listedBoth {
		t.Errorf("both replicas ran the purge (deletes: a=%d, b=%d), want one", a.deletes.Load(), b.deletes.Load())
	}
	if got := a.deletes.Load() + b.deletes.Load(); got != int64(len(expired)) {
		t.Errorf("delete calls = %d, want %d (one per expired ticket)", got, len(expired))
	}
	for _, id := range expired {
		var n int
		if err := e.db.QueryRow(`SELECT COUNT(*) FROM tickets WHERE id = $1`, id).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		if n != 0 {
			t.Errorf("expired ticket %s left after the purge", id)
		}
	}
}

func isClosed(ch chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// cancelDuringDelete cancels the purge context inside hardDeleteTicket, after
// the attachments are listed and before the row is deleted.
type cancelDuringDelete struct {
	database.Querier
	cancel context.CancelFunc
}

func (c *cancelDuringDelete) GetAttachmentsForTicket(ctx context.Context, id uuid.UUID) ([]database.TicketAttachment, error) {
	rows, err := c.Querier.GetAttachmentsForTicket(ctx, id)
	c.cancel()
	return rows, err
}

// advisoryLockHeld reports whether any session holds the session advisory
// lock key (bigint form: classid is the high and objid the low 32 bits).
func advisoryLockHeld(t *testing.T, db *sql.DB, key int64) bool {
	t.Helper()
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM pg_locks WHERE locktype = 'advisory' AND objsubid = 1
		AND classid = ($1::bigint >> 32)::oid AND objid = ($1::bigint & 4294967295)::oid`, key).Scan(&n)
	if err != nil {
		t.Fatalf("pg_locks: %v", err)
	}
	return n > 0
}

// otherSessionCanLock takes and releases key on a fresh connection.
func otherSessionCanLock(t *testing.T, db *sql.DB, key int64) bool {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("conn: %v", err)
	}
	defer func() { _ = conn.Close() }()
	var ok bool
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&ok); err != nil {
		t.Fatalf("try lock: %v", err)
	}
	if ok {
		if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, key); err != nil {
			t.Fatalf("unlock: %v", err)
		}
	}
	return ok
}

// TestTrashPurgeReleasesLockPG: the purge lock and its connection are given
// back after a normal pass, after a pass cancelled in the middle of a
// delete, and when unlock runs with the caller's context already cancelled.
func TestTrashPurgeReleasesLockPG(t *testing.T) {
	e := newPGEnv(t)
	client := e.user("client")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	expiredTicket := func() uuid.UUID {
		tk := e.ticket(ticketSpec{owner: client.ID, trashed: true})
		if _, err := e.db.Exec(`UPDATE tickets SET deleted_at = NOW() - INTERVAL '31 days' WHERE id = $1`, tk.ID); err != nil {
			t.Fatalf("age trash: %v", err)
		}
		return tk.ID
	}
	exists := func(id uuid.UUID) bool {
		var n int
		if err := e.db.QueryRow(`SELECT COUNT(*) FROM tickets WHERE id = $1`, id).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n > 0
	}
	checkReleased := func(t *testing.T) {
		t.Helper()
		if inUse := e.db.Stats().InUse; inUse != 0 {
			t.Errorf("lockDB connections in use = %d, want 0", inUse)
		}
		if advisoryLockHeld(t, e.db, advisoryLockTrashPurge) {
			t.Error("trash purge lock still held")
		}
		if !otherSessionCanLock(t, e.db, advisoryLockTrashPurge) {
			t.Error("another session cannot take the trash purge lock")
		}
	}

	t.Run("after a normal pass", func(t *testing.T) {
		id := expiredTicket()
		cfg := &apiConfig{DB: e.q, lockDB: e.db, Logger: logger}
		cfg.purgeExpiredTrash(context.Background())
		if exists(id) {
			t.Fatal("expired ticket not purged")
		}
		checkReleased(t)
	})

	t.Run("after a pass cancelled mid-delete", func(t *testing.T) {
		id := expiredTicket()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		cfg := &apiConfig{DB: &cancelDuringDelete{Querier: e.q, cancel: cancel}, lockDB: e.db, Logger: logger}
		cfg.purgeExpiredTrash(ctx)
		if ctx.Err() == nil {
			t.Fatal("the pass was not cancelled")
		}
		if !exists(id) {
			t.Fatal("ticket deleted after the purge context was cancelled")
		}
		checkReleased(t)
	})

	t.Run("unlock with a cancelled caller context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		unlock, acquired, err := tryAdvisoryLock(ctx, e.db, advisoryLockTrashPurge)
		if err != nil || !acquired {
			t.Fatalf("tryAdvisoryLock = %v, %v", acquired, err)
		}
		if !advisoryLockHeld(t, e.db, advisoryLockTrashPurge) {
			t.Fatal("pg_locks does not show the held lock")
		}
		if otherSessionCanLock(t, e.db, advisoryLockTrashPurge) {
			t.Fatal("another session took the lock while it was held")
		}
		cancel()
		unlock()
		checkReleased(t)
	})
}
