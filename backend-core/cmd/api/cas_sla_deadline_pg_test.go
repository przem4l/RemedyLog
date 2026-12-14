package main

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

// casReadHook is a Querier that runs a hook right after the n-th
// GetTicketById or after GetHandover has read its row, so a competing change
// commits in the window between a handler's read and its UPDATE, every run.
// Hooks write through the test's own connection, not through this wrapper.
type casReadHook struct {
	database.Querier
	ticketReads   *atomic.Int32
	fireOnRead    int32
	afterRead     func()
	afterHandover func()
	fired         *atomic.Bool
}

func (h casReadHook) GetTicketById(ctx context.Context, id uuid.UUID) (database.Ticket, error) {
	t, err := h.Querier.GetTicketById(ctx, id)
	if h.afterRead != nil && h.ticketReads.Add(1) == h.fireOnRead && h.fired.CompareAndSwap(false, true) {
		h.afterRead()
	}
	return t, err
}

func (h casReadHook) GetHandover(ctx context.Context, id uuid.UUID) (database.TicketHandover, error) {
	ho, err := h.Querier.GetHandover(ctx, id)
	if h.afterHandover != nil && h.fired.CompareAndSwap(false, true) {
		h.afterHandover()
	}
	return ho, err
}

// casHook installs a casReadHook and returns a function that removes it and
// reports whether the hook ran.
func (e *pgEnv) casHook(fireOnRead int32, afterRead, afterHandover func()) func() bool {
	reads, fired := new(atomic.Int32), new(atomic.Bool)
	restore := e.injectFailure(func(q database.Querier) database.Querier {
		return casReadHook{Querier: q, ticketReads: reads, fireOnRead: fireOnRead,
			afterRead: afterRead, afterHandover: afterHandover, fired: fired}
	})
	return func() bool {
		restore()
		return fired.Load()
	}
}

// casSuspendResume commits a full suspend and resume of ticketID that leaves
// suspended_at as it found it (NULL) and sla_deadline at newDeadline, as a
// real resume does after extending the deadline.
func (e *pgEnv) casSuspendResume(ticketID uuid.UUID, newDeadline time.Time) func() {
	return func() {
		if _, err := e.db.Exec(`UPDATE tickets SET is_suspended = TRUE, suspended_at = NOW() WHERE id = $1`, ticketID); err != nil {
			panic(fmt.Sprintf("hook suspend: %v", err))
		}
		if _, err := e.db.Exec(`UPDATE tickets SET is_suspended = FALSE, suspended_at = NULL, sla_deadline = $2 WHERE id = $1`,
			ticketID, newDeadline); err != nil {
			panic(fmt.Sprintf("hook resume: %v", err))
		}
	}
}

// TestSLADeadlineCASAfterSuspendResumePG: a handler computes the new
// sla_deadline from the row it read. If a full suspend and resume commits
// between that read and the UPDATE, suspended_at is NULL again but the
// deadline was extended; the UPDATE must match no row (409) instead of
// writing back the stale deadline.
func TestSLADeadlineCASAfterSuspendResumePG(t *testing.T) {
	env := newPGEnv(t)
	client := env.user("client")
	// Fixed instants: the tickets are not suspended when read, so the
	// handlers keep the stored deadline and do no business-hours math.
	staleDeadline := time.Date(2030, time.January, 8, 10, 0, 0, 0, time.UTC)
	extended := time.Date(2030, time.January, 8, 13, 0, 0, 0, time.UTC)

	type outcome struct {
		code     int
		body     []byte
		ticketID uuid.UUID
		assignee uuid.UUID
	}
	assertRefused := func(t *testing.T, o outcome) {
		t.Helper()
		if o.code != http.StatusConflict {
			t.Errorf("status = %d, want 409; %s", o.code, o.body)
		}
		got := env.load(o.ticketID)
		if !got.SlaDeadline.Valid || !got.SlaDeadline.Time.Equal(extended) {
			t.Errorf("sla_deadline = %v, want the concurrently extended %v (stale %v written back)", got.SlaDeadline.Time.UTC(), extended, staleDeadline)
		}
		if got.AssignedTo.UUID != o.assignee {
			t.Errorf("assigned_to = %v, want %v unchanged", got.AssignedTo.UUID, o.assignee)
		}
	}

	t.Run("unassign by assignee", func(t *testing.T) {
		junior := env.user("junior")
		tk := env.ticket(ticketSpec{owner: client.ID, assignee: junior.ID, deadline: staleDeadline})
		done := env.casHook(1, env.casSuspendResume(tk.ID, extended), nil)
		code, body := env.do(http.MethodPut, "/api/tickets/"+tk.ID.String()+"/unassign", junior, nil)
		if !done() {
			t.Fatal("hook did not run")
		}
		assertRefused(t, outcome{code, body, tk.ID, junior.ID})
	})

	t.Run("unassign by senior", func(t *testing.T) {
		junior, senior := env.user("junior"), env.user("senior")
		tk := env.ticket(ticketSpec{owner: client.ID, assignee: junior.ID, deadline: staleDeadline})
		done := env.casHook(1, env.casSuspendResume(tk.ID, extended), nil)
		code, body := env.do(http.MethodPut, "/api/tickets/"+tk.ID.String()+"/unassign", senior, nil)
		if !done() {
			t.Fatal("hook did not run")
		}
		assertRefused(t, outcome{code, body, tk.ID, junior.ID})
	})

	t.Run("force-assign", func(t *testing.T) {
		junior, other, senior := env.user("junior"), env.user("junior"), env.user("senior")
		tk := env.ticket(ticketSpec{owner: client.ID, assignee: junior.ID, deadline: staleDeadline})
		// Read 1 is the visibility check; read 2 is the one inside the
		// transaction that the new deadline is computed from.
		done := env.casHook(2, env.casSuspendResume(tk.ID, extended), nil)
		code, body := env.do(http.MethodPut, "/api/tickets/"+tk.ID.String()+"/force_assign", senior,
			map[string]string{"assigned_to": other.ID.String()})
		if !done() {
			t.Fatal("hook did not run")
		}
		assertRefused(t, outcome{code, body, tk.ID, junior.ID})
	})

	t.Run("handover accept", func(t *testing.T) {
		from, to := env.user("junior"), env.user("junior")
		tk := env.ticket(ticketSpec{owner: client.ID, assignee: from.ID, deadline: staleDeadline})
		h := env.handover(tk.ID, from.ID, to.ID)
		// Read 1 is the early terminal check; read 2 follows the lock.
		done := env.casHook(2, env.casSuspendResume(tk.ID, extended), nil)
		code, body := env.do(http.MethodPost, "/api/handovers/"+h.ID.String()+"/respond", to,
			map[string]string{"status": handoverStatusAccepted})
		if !done() {
			t.Fatal("hook did not run")
		}
		assertRefused(t, outcome{code, body, tk.ID, from.ID})
		if s := env.handoverStatus(h.ID); s != handoverStatusPending {
			t.Errorf("handover status = %s, want %s", s, handoverStatusPending)
		}
	})

	t.Run("resume after a deadline rewrite", func(t *testing.T) {
		// suspended_at alone already catches a full resume and suspend here;
		// this checks that resume also compares sla_deadline.
		junior := env.user("junior")
		tk := env.ticket(ticketSpec{owner: client.ID, assignee: junior.ID, suspended: true, deadline: staleDeadline})
		done := env.casHook(1, func() {
			if _, err := env.db.Exec(`UPDATE tickets SET sla_deadline = $2 WHERE id = $1`, tk.ID, extended); err != nil {
				panic(err)
			}
		}, nil)
		code, body := env.do(http.MethodPut, "/api/tickets/"+tk.ID.String()+"/resume", junior, nil)
		if !done() {
			t.Fatal("hook did not run")
		}
		assertRefused(t, outcome{code, body, tk.ID, junior.ID})
		if !env.load(tk.ID).IsSuspended {
			t.Error("ticket was resumed")
		}
	})

	t.Run("control: unrelated write in the window", func(t *testing.T) {
		junior := env.user("junior")
		tk := env.ticket(ticketSpec{owner: client.ID, assignee: junior.ID, deadline: staleDeadline})
		done := env.casHook(1, func() {
			if _, err := env.db.Exec(`UPDATE tickets SET updated_at = NOW() WHERE id = $1`, tk.ID); err != nil {
				panic(err)
			}
		}, nil)
		code, body := env.do(http.MethodPut, "/api/tickets/"+tk.ID.String()+"/unassign", junior, nil)
		if !done() {
			t.Fatal("hook did not run")
		}
		if code != http.StatusOK {
			t.Fatalf("status = %d, want 200; %s", code, body)
		}
		if got := env.load(tk.ID); got.AssignedTo.Valid || !got.SlaDeadline.Time.Equal(staleDeadline) {
			t.Errorf("after unassign: assigned_to = %v, sla_deadline = %v", got.AssignedTo, got.SlaDeadline.Time.UTC())
		}
	})
}

// TestHandoverTicketDeletedAfterReadPG: the ticket is hard-deleted after the
// handover row was read (the delete cascades to the handover). Accepting it
// is a state change like any other, answered 409, not 500.
func TestHandoverTicketDeletedAfterReadPG(t *testing.T) {
	env := newPGEnv(t)
	client := env.user("client")

	deleteTicket := func(id uuid.UUID) func() {
		return func() {
			if _, err := env.db.Exec(`DELETE FROM tickets WHERE id = $1`, id); err != nil {
				panic(err)
			}
		}
	}

	t.Run("addressee accepts", func(t *testing.T) {
		from, to := env.user("junior"), env.user("junior")
		tk := env.ticket(ticketSpec{owner: client.ID, assignee: from.ID})
		h := env.handover(tk.ID, from.ID, to.ID)
		done := env.casHook(0, nil, deleteTicket(tk.ID))
		code, body := env.do(http.MethodPost, "/api/handovers/"+h.ID.String()+"/respond", to,
			map[string]string{"status": handoverStatusAccepted})
		if !done() {
			t.Fatal("hook did not run")
		}
		if code != http.StatusConflict {
			t.Errorf("status = %d, want 409; %s", code, body)
		}
	})

	t.Run("senior resolves", func(t *testing.T) {
		from, to, senior := env.user("junior"), env.user("junior"), env.user("senior")
		tk := env.ticket(ticketSpec{owner: client.ID, assignee: from.ID})
		h := env.handover(tk.ID, from.ID, to.ID)
		done := env.casHook(0, nil, deleteTicket(tk.ID))
		code, body := env.do(http.MethodPut, "/api/handovers/"+h.ID.String()+"/admin_resolve", senior,
			map[string]string{"action": "accept"})
		if !done() {
			t.Fatal("hook did not run")
		}
		if code != http.StatusConflict {
			t.Errorf("status = %d, want 409; %s", code, body)
		}
	})
}
