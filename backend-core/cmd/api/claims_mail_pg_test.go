package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/przem4l/remedylog/internal/database"
)

// claimsMailer records ticket notices by recipient. With fail set it
// returns an error, like an SMTP server that is down.
type claimsMailer struct {
	mu   sync.Mutex
	to   []string
	fail bool
}

func (m *claimsMailer) SendPasswordReset(context.Context, string, string) error { return nil }

func (m *claimsMailer) SendTicketNotice(_ context.Context, to, _, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.to = append(m.to, to)
	if m.fail {
		return errors.New("smtp down")
	}
	return nil
}

// take returns the recipients recorded since the last call.
func (m *claimsMailer) take() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.to
	m.to = nil
	return out
}

// claimsCreateTicket creates a ticket through the API and returns it.
func claimsCreateTicket(t *testing.T, e *pgEnv, caller database.User, category, subcategory string) Ticket {
	t.Helper()
	body := map[string]any{"title": "claims ticket", "description": "claims", "category": category, "priority": "Medium"}
	if subcategory != "" {
		body["subcategory"] = subcategory
	}
	code, out := e.do("POST", "/api/tickets", caller, body)
	if code != http.StatusCreated {
		t.Fatalf("create ticket: status = %d; %s", code, out)
	}
	var tk Ticket
	if err := json.Unmarshal(out, &tk); err != nil {
		t.Fatalf("decode ticket: %v", err)
	}
	return tk
}

// claimsStep sends a request and fails unless it answers want.
func claimsStep(t *testing.T, e *pgEnv, method, path string, caller database.User, body any, want int) []byte {
	t.Helper()
	code, out := e.do(method, path, caller, body)
	if code != want {
		t.Fatalf("%s %s: status = %d, want %d; %s", method, path, code, want, out)
	}
	return out
}

// TestClaimsTicketMailPG pins docs/usage.md "Ticket mail": who gets a notice after
// each ticket action, through the real router on Postgres. A senior's
// handover accept mails the addressee and a senior's reassign mails the
// target. The actor never gets mail for their own action, so a claim and a
// handover accepted by its addressee send nothing; suspend, resume, handover request, resolve,
// approve, close, and trash send nothing; an SMTP error does not undo the
// write.
func TestClaimsTicketMailPG(t *testing.T) {
	e := newPGEnv(t)
	mailer := &claimsMailer{}
	e.cfg.Mailer = mailer

	senior := e.user("senior")
	tech := e.user("junior")
	tech2 := e.user("junior")
	tech3 := e.user("mid")
	client := e.user("client")

	expect := func(t *testing.T, step string, want ...string) {
		t.Helper()
		got := mailer.take()
		if len(got) != len(want) {
			t.Fatalf("%s: mail to %v, want %v", step, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: mail to %v, want %v", step, got, want)
			}
		}
	}

	claimsStep(t, e, "POST", "/api/routing-rules", senior,
		map[string]any{"category": "Hardware", "subcategory": "Printer", "assigned_to": tech.ID}, http.StatusCreated)

	routed := claimsCreateTicket(t, e, client, "Hardware", "Printer")
	if routed.AssignedTo == nil || *routed.AssignedTo != tech.ID {
		t.Fatalf("auto-route: assigned_to = %v, want %s", routed.AssignedTo, tech.ID)
	}
	expect(t, "create that auto-assigns", tech.Email)
	if got := claimsAuditActions(t, e, routed); len(got) != 2 || got[0] != "TICKET_CREATED" || got[1] != "AUTO_ROUTED" {
		t.Fatalf("auto-routed create audit = %v, want [TICKET_CREATED AUTO_ROUTED]", got)
	}
	routedPath := "/api/tickets/" + routed.ID.String()

	open := claimsCreateTicket(t, e, client, "Software", "Word")
	expect(t, "create without a rule")
	openPath := "/api/tickets/" + open.ID.String()

	claimsStep(t, e, "PUT", openPath+"/assign", tech2, nil, http.StatusOK)
	expect(t, "claim (the new assignee is the actor)")

	claimsStep(t, e, "PUT", openPath+"/force_assign", senior, map[string]any{"assigned_to": tech.ID}, http.StatusOK)
	expect(t, "force-assign", tech.Email)

	claimsStep(t, e, "POST", routedPath+"/comments", client, map[string]any{"content": "any news?"}, http.StatusCreated)
	expect(t, "client comment", tech.Email)
	claimsStep(t, e, "POST", routedPath+"/comments", tech, map[string]any{"content": "on it"}, http.StatusCreated)
	expect(t, "assignee comment", client.Email)

	claimsStep(t, e, "PUT", routedPath+"/suspend", tech, nil, http.StatusOK)
	expect(t, "suspend")
	claimsStep(t, e, "PUT", routedPath+"/resume", tech, nil, http.StatusOK)
	expect(t, "resume")

	// Handover accepted by its addressee: the new assignee is the actor.
	out := claimsStep(t, e, "POST", routedPath+"/handover", tech, map[string]any{"to_user": tech2.ID}, http.StatusCreated)
	expect(t, "handover request")
	var h Handover
	if err := json.Unmarshal(out, &h); err != nil {
		t.Fatalf("decode handover: %v", err)
	}
	claimsStep(t, e, "POST", "/api/handovers/"+h.ID.String()+"/respond", tech2, map[string]any{"status": handoverStatusAccepted}, http.StatusOK)
	expect(t, "handover accepted by the addressee")

	// Handover accepted by a senior: the new assignee is not the actor.
	out = claimsStep(t, e, "POST", openPath+"/handover", tech, map[string]any{"to_user": tech2.ID}, http.StatusCreated)
	expect(t, "second handover request")
	if err := json.Unmarshal(out, &h); err != nil {
		t.Fatalf("decode handover: %v", err)
	}
	claimsStep(t, e, "PUT", "/api/handovers/"+h.ID.String()+"/admin_resolve", senior, map[string]any{"action": "accept"}, http.StatusOK)
	expect(t, "handover accepted by a senior", tech2.Email)

	// Handover reassigned by a senior to a third user: the target gets the
	// mail, not the handover's addressee.
	third := claimsCreateTicket(t, e, client, "Software", "Outlook")
	expect(t, "third create without a rule")
	thirdPath := "/api/tickets/" + third.ID.String()
	claimsStep(t, e, "PUT", thirdPath+"/assign", tech, nil, http.StatusOK)
	out = claimsStep(t, e, "POST", thirdPath+"/handover", tech, map[string]any{"to_user": tech2.ID}, http.StatusCreated)
	expect(t, "third handover request")
	if err := json.Unmarshal(out, &h); err != nil {
		t.Fatalf("decode handover: %v", err)
	}
	claimsStep(t, e, "PUT", "/api/handovers/"+h.ID.String()+"/admin_resolve", senior,
		map[string]any{"action": "reassign", "target_user_id": tech3.ID}, http.StatusOK)
	expect(t, "handover reassigned by a senior", tech3.Email)
	if stored := e.load(third.ID); !stored.AssignedTo.Valid || stored.AssignedTo.UUID != tech3.ID {
		t.Fatalf("reassigned ticket: assigned_to = %v, want %s", stored.AssignedTo, tech3.ID)
	}

	claimsStep(t, e, "PUT", routedPath+"/resolve", tech2, nil, http.StatusOK)
	claimsStep(t, e, "PUT", routedPath+"/client_approve", client, nil, http.StatusOK)
	claimsStep(t, e, "PUT", routedPath+"/close", senior, nil, http.StatusOK)
	claimsStep(t, e, "PUT", openPath+"/trash", client, nil, http.StatusNoContent)
	expect(t, "resolve, approve, close, trash")

	// SMTP failure: the ticket is still created and auto-assigned.
	mailer.fail = true
	failed := claimsCreateTicket(t, e, client, "Hardware", "Printer")
	expect(t, "create while SMTP fails", tech.Email)
	if stored := e.load(failed.ID); !stored.AssignedTo.Valid || stored.AssignedTo.UUID != tech.ID {
		t.Fatalf("ticket created while SMTP fails: assigned_to = %v", stored.AssignedTo)
	}
}
