package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/sla"
)

func (e *pgEnv) auditCount(ticketID uuid.UUID, action string) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE ticket_id = $1 AND action = $2`, ticketID, action).Scan(&n); err != nil {
		e.t.Fatalf("count audit: %v", err)
	}
	return n
}

// TestRestoreRespectsCapPG: a restored ticket counts again in the assignee's
// active work, so restore must not push the assignee over the cap. At cap, or
// when the assignee is no longer staff, the ticket comes back unassigned with
// its suspension cleared and the SLA deadline recomputed in business time.
func TestRestoreRespectsCapPG(t *testing.T) {
	e := newPGEnv(t)
	owner := e.user("client")
	e.setCap("junior", 1)

	restore := func(t *testing.T, id uuid.UUID) Ticket {
		t.Helper()
		got, out := e.do("PUT", "/api/tickets/"+id.String()+"/restore", owner, nil)
		if got != http.StatusOK {
			t.Fatalf("restore status = %d, want 200; body=%s", got, out)
		}
		var tk Ticket
		if err := json.Unmarshal(out, &tk); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return tk
	}

	t.Run("assignee at cap gets the ticket back unassigned", func(t *testing.T) {
		tech := e.user("junior")
		// A pause of several days always spans business time, so the
		// recomputed deadline is strictly later than the stale one at any
		// time of the week.
		pausedAt := time.Now().Add(-8 * 24 * time.Hour)
		trashed := e.ticket(ticketSpec{owner: owner.ID, assignee: tech.ID, suspended: true, suspendedAt: pausedAt, trashed: true})
		_ = e.ticket(ticketSpec{owner: owner.ID, assignee: tech.ID}) // claimed after the trash, fills the cap

		bh, err := e.cfg.loadBusinessHours(context.Background())
		if err != nil {
			t.Fatalf("business hours: %v", err)
		}
		before := time.Now()
		got := restore(t, trashed.ID)
		after := time.Now()

		if got.AssignedTo != nil || got.IsSuspended || got.DeletedAt != nil {
			t.Fatalf("response = assigned %v suspended %v deleted %v, want unassigned, running, live", got.AssignedTo, got.IsSuspended, got.DeletedAt)
		}
		stored := e.load(trashed.ID)
		if stored.AssignedTo.Valid || stored.IsSuspended || stored.SuspendedAt.Valid || stored.DeletedAt.Valid {
			t.Fatalf("stored = %+v, want unassigned, not suspended, live", stored)
		}
		lo := sla.ExtendDeadlineAfterPause(trashed.SlaDeadline.Time, trashed.SuspendedAt.Time, before, bh)
		hi := sla.ExtendDeadlineAfterPause(trashed.SlaDeadline.Time, trashed.SuspendedAt.Time, after, bh)
		if !lo.After(trashed.SlaDeadline.Time) {
			t.Fatalf("fixture does not separate stale and recomputed deadlines: %v vs %v", lo, trashed.SlaDeadline.Time)
		}
		if !stored.SlaDeadline.Time.After(trashed.SlaDeadline.Time) {
			t.Fatalf("sla_deadline = %v, want extended past the stale %v", stored.SlaDeadline.Time, trashed.SlaDeadline.Time)
		}
		if d := stored.SlaDeadline.Time; d.Before(lo.Add(-time.Millisecond)) || d.After(hi.Add(time.Millisecond)) {
			t.Fatalf("sla_deadline = %v, want business-time extension in [%v, %v]", d, lo, hi)
		}
		if n, err := e.q.GetActiveTicketsCount(context.Background(), uuid.NullUUID{UUID: tech.ID, Valid: true}); err != nil || n != 1 {
			t.Fatalf("assignee active count = %d (%v), want 1", n, err)
		}
		if e.auditCount(trashed.ID, "TICKET_RESTORED") != 1 || e.auditCount(trashed.ID, "TICKET_UNASSIGNED") != 1 {
			t.Fatalf("want TICKET_RESTORED and TICKET_UNASSIGNED audit rows")
		}
	})

	t.Run("assignee under cap keeps the ticket", func(t *testing.T) {
		tech := e.user("junior")
		trashed := e.ticket(ticketSpec{owner: owner.ID, assignee: tech.ID, suspended: true, trashed: true})
		got := restore(t, trashed.ID)
		if got.AssignedTo == nil || *got.AssignedTo != tech.ID || !got.IsSuspended {
			t.Fatalf("response assigned=%v suspended=%v, want kept as before trash", got.AssignedTo, got.IsSuspended)
		}
		stored := e.load(trashed.ID)
		if !stored.SlaDeadline.Time.Equal(trashed.SlaDeadline.Time) || !stored.SuspendedAt.Valid {
			t.Fatalf("SLA fields changed on a plain restore: %+v", stored)
		}
		if e.auditCount(trashed.ID, "TICKET_UNASSIGNED") != 0 {
			t.Fatal("plain restore wrote TICKET_UNASSIGNED")
		}
	})

	t.Run("assignee no longer staff gets the ticket back unassigned", func(t *testing.T) {
		tech := e.user("mid")
		trashed := e.ticket(ticketSpec{owner: owner.ID, assignee: tech.ID, trashed: true})
		e.setRole(tech.ID, "client")
		if got := restore(t, trashed.ID); got.AssignedTo != nil {
			t.Fatalf("assigned to %v, want unassigned", *got.AssignedTo)
		}
	})

	t.Run("terminal ticket restores as today even at cap", func(t *testing.T) {
		tech := e.user("junior")
		trashed := e.ticket(ticketSpec{owner: owner.ID, assignee: tech.ID, status: ticketStatusSolved, trashed: true})
		_ = e.ticket(ticketSpec{owner: owner.ID, assignee: tech.ID})
		if got := restore(t, trashed.ID); got.AssignedTo == nil || *got.AssignedTo != tech.ID {
			t.Fatalf("assigned = %v, want %v", got.AssignedTo, tech.ID)
		}
	})
}

// TestHandoverTerminalTicketPG: a Pending handover accepted after the ticket
// was resolved must not move the ticket. The request answers 409 and the
// handover is cancelled.
func TestHandoverTerminalTicketPG(t *testing.T) {
	e := newPGEnv(t)
	owner := e.user("client")
	from := e.user("junior")
	admin := e.user("admin")

	cases := []struct {
		name   string
		status string
		call   func(hID uuid.UUID, to uuid.UUID) (int, []byte)
	}{
		{"target accepts a Solved ticket", ticketStatusSolved, func(hID, to uuid.UUID) (int, []byte) {
			return e.do("POST", "/api/handovers/"+hID.String()+"/respond", e.mustUser(to), map[string]any{"status": handoverStatusAccepted})
		}},
		{"admin accepts a Client Approved ticket", ticketStatusClientApproved, func(hID, _ uuid.UUID) (int, []byte) {
			return e.do("PUT", "/api/handovers/"+hID.String()+"/admin_resolve", admin, map[string]any{"action": "accept"})
		}},
		{"admin reassigns a Closed ticket", ticketStatusClosed, func(hID, _ uuid.UUID) (int, []byte) {
			return e.do("PUT", "/api/handovers/"+hID.String()+"/admin_resolve", admin, map[string]any{"action": "reassign", "target_user_id": admin.ID})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			to := e.user("mid")
			tk := e.ticket(ticketSpec{owner: owner.ID, assignee: from.ID})
			h := e.handover(tk.ID, from.ID, to.ID)
			if _, err := e.db.Exec(`UPDATE tickets SET status = $2 WHERE id = $1`, tk.ID, tc.status); err != nil {
				t.Fatalf("set status: %v", err)
			}
			got, out := tc.call(h.ID, to.ID)
			if got != http.StatusConflict {
				t.Fatalf("status = %d, want 409; body=%s", got, out)
			}
			after := e.load(tk.ID)
			if after.AssignedTo.UUID != from.ID || after.Status != tc.status {
				t.Fatalf("ticket = assignee %v status %q, want unchanged", after.AssignedTo.UUID, after.Status)
			}
			if st := e.handoverStatus(h.ID); st != handoverStatusCancelled {
				t.Fatalf("handover status = %q, want Cancelled", st)
			}
		})
	}
}
