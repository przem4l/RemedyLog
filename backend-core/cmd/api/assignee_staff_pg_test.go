package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

// TestAssigneeMustBeStaffWritePG pins write-time validation: every endpoint
// that names an assignee rejects a client with 400 and changes nothing.
func TestAssigneeMustBeStaffWritePG(t *testing.T) {
	e := newPGEnv(t)
	owner := e.user("client")
	clientTarget := e.user("client")
	junior := e.user("junior")
	senior := e.user("senior")
	admin := e.user("admin")

	t.Run("routing rule create", func(t *testing.T) {
		body := map[string]any{"category": "Hardware", "subcategory": "Printer", "assigned_to": clientTarget.ID}
		if got, out := e.do("POST", "/api/routing-rules", senior, body); got != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", got, out)
		}
		body["assigned_to"] = junior.ID
		if got, out := e.do("POST", "/api/routing-rules", senior, body); got != http.StatusCreated {
			t.Fatalf("staff assignee status = %d, want 201; body=%s", got, out)
		}
	})

	t.Run("VIP routing create", func(t *testing.T) {
		body := map[string]any{"client_id": owner.ID, "technician_id": clientTarget.ID}
		if got, out := e.do("POST", "/api/vip-routing", admin, body); got != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", got, out)
		}
	})

	t.Run("force-assign target", func(t *testing.T) {
		tk := e.ticket(ticketSpec{owner: owner.ID})
		got, out := e.do("PUT", "/api/tickets/"+tk.ID.String()+"/force_assign", senior, map[string]any{"assigned_to": clientTarget.ID})
		if got != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", got, out)
		}
		if after := e.load(tk.ID); after.AssignedTo.Valid {
			t.Fatalf("ticket was assigned to %v", after.AssignedTo.UUID)
		}
	})

	t.Run("handover create target", func(t *testing.T) {
		tk := e.ticket(ticketSpec{owner: owner.ID, assignee: junior.ID})
		got, out := e.do("POST", "/api/tickets/"+tk.ID.String()+"/handover", junior, map[string]any{"to_user": clientTarget.ID})
		if got != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", got, out)
		}
	})

	t.Run("admin reassign target", func(t *testing.T) {
		tk := e.ticket(ticketSpec{owner: owner.ID, assignee: junior.ID})
		h := e.handover(tk.ID, junior.ID, senior.ID)
		body := map[string]any{"action": "reassign", "target_user_id": clientTarget.ID}
		if got, out := e.do("PUT", "/api/handovers/"+h.ID.String()+"/admin_resolve", admin, body); got != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", got, out)
		}
		if after := e.load(tk.ID); after.AssignedTo.UUID != junior.ID {
			t.Fatalf("ticket moved to %v", after.AssignedTo.UUID)
		}
	})
}

// TestHandoverTargetDemotedPG: accepting a handover whose target is no longer
// staff answers 409, leaves the ticket with the sender, and cancels the
// handover so it does not stay Pending forever.
func TestHandoverTargetDemotedPG(t *testing.T) {
	e := newPGEnv(t)
	owner := e.user("client")
	from := e.user("junior")
	admin := e.user("admin")

	t.Run("target accepts", func(t *testing.T) {
		to := e.user("junior")
		tk := e.ticket(ticketSpec{owner: owner.ID, assignee: from.ID})
		h := e.handover(tk.ID, from.ID, to.ID)
		e.setRole(to.ID, "client")
		got, out := e.do("POST", "/api/handovers/"+h.ID.String()+"/respond", to, map[string]any{"status": handoverStatusAccepted})
		if got != http.StatusConflict {
			t.Fatalf("status = %d, want 409; body=%s", got, out)
		}
		if after := e.load(tk.ID); after.AssignedTo.UUID != from.ID {
			t.Fatalf("ticket moved to %v", after.AssignedTo.UUID)
		}
		if st := e.handoverStatus(h.ID); st != handoverStatusCancelled {
			t.Fatalf("handover status = %q, want Cancelled", st)
		}
	})

	t.Run("admin accepts", func(t *testing.T) {
		to := e.user("mid")
		tk := e.ticket(ticketSpec{owner: owner.ID, assignee: from.ID})
		h := e.handover(tk.ID, from.ID, to.ID)
		e.setRole(to.ID, "client")
		got, out := e.do("PUT", "/api/handovers/"+h.ID.String()+"/admin_resolve", admin, map[string]any{"action": "accept"})
		if got != http.StatusConflict {
			t.Fatalf("status = %d, want 409; body=%s", got, out)
		}
		if after := e.load(tk.ID); after.AssignedTo.UUID != from.ID {
			t.Fatalf("ticket moved to %v", after.AssignedTo.UUID)
		}
		if st := e.handoverStatus(h.ID); st != handoverStatusCancelled {
			t.Fatalf("handover status = %q, want Cancelled", st)
		}
	})
}

// TestAutoRouteSkipsNonStaffPG: a routing rule or VIP mapping whose assignee
// was demoted to client after the rule was written is treated as "no
// candidate": create answers 201, never 500.
func TestAutoRouteSkipsNonStaffPG(t *testing.T) {
	e := newPGEnv(t)
	senior := e.user("senior")
	admin := e.user("admin")

	createAs := func(t *testing.T, caller uuid.UUID, category string) Ticket {
		t.Helper()
		got, out := e.do("POST", "/api/tickets", e.mustUser(caller), map[string]any{
			"title": "Printer", "description": "Broken", "category": category,
		})
		if got != http.StatusCreated {
			t.Fatalf("create status = %d, want 201; body=%s", got, out)
		}
		var tk Ticket
		if err := json.Unmarshal(out, &tk); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return tk
	}

	t.Run("demoted rule assignee leaves the ticket unassigned", func(t *testing.T) {
		client := e.user("client")
		tech := e.user("junior")
		if got, out := e.do("POST", "/api/routing-rules", senior, map[string]any{"category": "Network", "assigned_to": tech.ID}); got != http.StatusCreated {
			t.Fatalf("rule create = %d; body=%s", got, out)
		}
		e.setRole(tech.ID, "client")
		if tk := createAs(t, client.ID, "Network"); tk.AssignedTo != nil {
			t.Fatalf("ticket assigned to %v, want unassigned", *tk.AssignedTo)
		}
	})

	t.Run("demoted VIP technician falls through to the routing rule", func(t *testing.T) {
		client := e.user("client")
		vip := e.user("mid")
		ruleTech := e.user("senior")
		if got, out := e.do("POST", "/api/routing-rules", senior, map[string]any{"category": "Software", "assigned_to": ruleTech.ID}); got != http.StatusCreated {
			t.Fatalf("rule create = %d; body=%s", got, out)
		}
		if got, out := e.do("POST", "/api/vip-routing", admin, map[string]any{"client_id": client.ID, "technician_id": vip.ID}); got != http.StatusCreated {
			t.Fatalf("vip create = %d; body=%s", got, out)
		}
		e.setRole(vip.ID, "client")
		tk := createAs(t, client.ID, "Software")
		if tk.AssignedTo == nil || *tk.AssignedTo != ruleTech.ID {
			t.Fatalf("ticket assigned to %v, want rule technician %v", tk.AssignedTo, ruleTech.ID)
		}
	})
}

// TestDemoteUserWithActiveTicketsPG: demoting a technician to client is
// refused with 409 while they hold active work, and allowed otherwise.
func TestDemoteUserWithActiveTicketsPG(t *testing.T) {
	e := newPGEnv(t)
	admin := e.user("admin")
	owner := e.user("client")

	t.Run("active ticket blocks demotion", func(t *testing.T) {
		tech := e.user("junior")
		_ = e.ticket(ticketSpec{owner: owner.ID, assignee: tech.ID})
		got, out := e.do("PUT", "/api/users/"+tech.ID.String()+"/role", admin, map[string]any{"role": "client"})
		if got != http.StatusConflict {
			t.Fatalf("status = %d, want 409; body=%s", got, out)
		}
		if u := e.mustUser(tech.ID); u.Role != "junior" {
			t.Fatalf("role = %q, want junior", u.Role)
		}
	})

	t.Run("only terminal or trashed tickets allow demotion", func(t *testing.T) {
		tech := e.user("mid")
		_ = e.ticket(ticketSpec{owner: owner.ID, assignee: tech.ID, status: ticketStatusSolved})
		_ = e.ticket(ticketSpec{owner: owner.ID, assignee: tech.ID, trashed: true})
		got, out := e.do("PUT", "/api/users/"+tech.ID.String()+"/role", admin, map[string]any{"role": "client"})
		if got != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", got, out)
		}
	})

	t.Run("staff to staff with active tickets is allowed", func(t *testing.T) {
		tech := e.user("junior")
		_ = e.ticket(ticketSpec{owner: owner.ID, assignee: tech.ID})
		got, out := e.do("PUT", "/api/users/"+tech.ID.String()+"/role", admin, map[string]any{"role": "mid"})
		if got != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", got, out)
		}
	})

	t.Run("missing user is 404", func(t *testing.T) {
		got, out := e.do("PUT", "/api/users/"+uuid.NewString()+"/role", admin, map[string]any{"role": "client"})
		if got != http.StatusNotFound {
			t.Fatalf("status = %d, want 404; body=%s", got, out)
		}
	})
}
