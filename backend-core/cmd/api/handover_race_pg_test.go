package main

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/przem4l/remedylog/internal/sla"
)

// TestHandoverAcceptReadsTicketAfterAssigneeLockPG: an accept that waits on
// the target's row lock must compute the SLA deadline from the ticket as it
// is after the lock. Here the ticket is suspended while the accept waits; the
// transfer clears the suspension, so the deadline must carry the paused
// business time instead of the stale pre-lock value.
func TestHandoverAcceptReadsTicketAfterAssigneeLockPG(t *testing.T) {
	e := newPGEnv(t)
	owner := e.user("client")
	from := e.user("junior")
	to := e.user("mid")
	tk := e.ticket(ticketSpec{owner: owner.ID, assignee: from.ID})
	h := e.handover(tk.ID, from.ID, to.ID)
	pausedAt := time.Now().Add(-8 * 24 * time.Hour).Truncate(time.Second)

	commit := e.holdUserLock(t, to.ID)
	res := e.doAsync("POST", "/api/handovers/"+h.ID.String()+"/respond", to.ID, map[string]any{"status": handoverStatusAccepted})
	assertBlocked(t, res)
	before := time.Now()
	commit(`UPDATE tickets SET is_suspended = TRUE, suspended_at = $2 WHERE id = $1`, tk.ID, pausedAt)
	r := <-res
	after := time.Now()

	// Nothing changes the ticket after the lock is released, so an accept
	// that reads the ticket after the lock must succeed. A 409 here means the
	// deadline was computed from a pre-lock read (the suspended_at guard
	// caught it); a 200 with the original deadline means the pause was lost.
	if r.code != http.StatusOK {
		t.Fatalf("accept = %d, want 200; body=%s; handover %s", r.code, r.body, e.handoverStatus(h.ID))
	}
	bh, err := e.cfg.loadBusinessHours(context.Background())
	if err != nil {
		t.Fatalf("business hours: %v", err)
	}
	lo := sla.ExtendDeadlineAfterPause(tk.SlaDeadline.Time, pausedAt, before, bh)
	hi := sla.ExtendDeadlineAfterPause(tk.SlaDeadline.Time, pausedAt, after, bh)
	if lo.Equal(tk.SlaDeadline.Time) {
		t.Fatalf("fixture does not separate stale and fresh deadlines")
	}
	stored := e.load(tk.ID)
	if stored.AssignedTo.UUID != to.ID || stored.IsSuspended || stored.SuspendedAt.Valid {
		t.Fatalf("ticket = assignee %v suspended %v, want moved to %v and running", stored.AssignedTo.UUID, stored.IsSuspended, to.ID)
	}
	if d := stored.SlaDeadline.Time; d.Before(lo.Add(-time.Millisecond)) || d.After(hi.Add(time.Millisecond)) {
		t.Fatalf("sla_deadline = %v, want business-time extension in [%v, %v] (stale pre-lock value %v)", d, lo, hi, tk.SlaDeadline.Time)
	}
}

// TestHandoverReassignTargetDemotedKeepsPendingPG: an admin reassign names an
// ad-hoc target, not the handover's ToUser. If that target is demoted while
// the reassign waits on its row lock, the reassign fails with 409 and the
// handover stays Pending: it can still be accepted by its own target.
func TestHandoverReassignTargetDemotedKeepsPendingPG(t *testing.T) {
	e := newPGEnv(t)
	owner := e.user("client")
	admin := e.user("admin")
	from := e.user("junior")
	to := e.user("mid")
	target := e.user("senior")
	tk := e.ticket(ticketSpec{owner: owner.ID, assignee: from.ID})
	h := e.handover(tk.ID, from.ID, to.ID)

	commit := e.holdUserLock(t, target.ID)
	res := e.doAsync("PUT", "/api/handovers/"+h.ID.String()+"/admin_resolve", admin.ID, map[string]any{"action": "reassign", "target_user_id": target.ID})
	assertBlocked(t, res)
	commit(`UPDATE users SET role = 'client' WHERE id = $1`, target.ID)

	r := <-res
	if r.code != http.StatusConflict {
		t.Fatalf("reassign = %d, want 409; body=%s", r.code, r.body)
	}
	if st := e.handoverStatus(h.ID); st != handoverStatusPending {
		t.Fatalf("handover status = %q, want Pending", st)
	}
	if after := e.load(tk.ID); after.AssignedTo.UUID != from.ID {
		t.Fatalf("ticket moved to %v", after.AssignedTo.UUID)
	}
}
