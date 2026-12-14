package main

import (
	"net/http"
	"testing"
)

// TestInvariantMissingRoleLimitIsServerErrorPG: a staff role without a
// role_settings row is a configuration fault. Claim and force-assign answer
// 500 and assign nothing; they must not report it as "already assigned"
// (403) or "ticket changed" (409), which would blame the client.
func TestInvariantMissingRoleLimitIsServerErrorPG(t *testing.T) {
	e := newPGEnv(t)
	owner := e.user("client")
	senior := e.user("senior")
	mid := e.user("mid")
	if _, err := e.db.Exec(`DELETE FROM role_settings WHERE role_name = 'mid'`); err != nil {
		t.Fatalf("delete role_settings row: %v", err)
	}

	t.Run("claim", func(t *testing.T) {
		ticket := e.ticket(ticketSpec{owner: owner.ID})
		code, body := e.do(http.MethodPut, "/api/tickets/"+ticket.ID.String()+"/assign", mid, nil)
		if code != http.StatusInternalServerError {
			t.Fatalf("claim by a role without limits: status = %d, want 500; body=%s", code, body)
		}
		if got := e.load(ticket.ID); got.AssignedTo.Valid {
			t.Fatalf("ticket assigned to %s after a failed claim", got.AssignedTo.UUID)
		}
	})

	t.Run("force-assign", func(t *testing.T) {
		ticket := e.ticket(ticketSpec{owner: owner.ID})
		code, body := e.do(http.MethodPut, "/api/tickets/"+ticket.ID.String()+"/force_assign", senior, map[string]any{"assigned_to": mid.ID})
		if code != http.StatusInternalServerError {
			t.Fatalf("force-assign to a role without limits: status = %d, want 500; body=%s", code, body)
		}
		if got := e.load(ticket.ID); got.AssignedTo.Valid {
			t.Fatalf("ticket assigned to %s after a failed force-assign", got.AssignedTo.UUID)
		}
	})
}
