package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

// TestRoutingPrecedencePG: with a category-only rule and a
// category+subcategory rule for the same category, a ticket with that
// subcategory goes to the specific rule's assignee, whatever order the rules
// were created in.
func TestRoutingPrecedencePG(t *testing.T) {
	e := newPGEnv(t)
	senior := e.user("senior")
	client := e.user("client")
	anyTech := e.user("junior")
	printerTech := e.user("mid")

	for _, body := range []map[string]any{
		{"category": "Hardware", "assigned_to": anyTech.ID},
		{"category": "Hardware", "subcategory": "Printer", "assigned_to": printerTech.ID},
	} {
		if got, out := e.do("POST", "/api/routing-rules", senior, body); got != http.StatusCreated {
			t.Fatalf("rule create = %d; body=%s", got, out)
		}
	}

	create := func(sub any) Ticket {
		t.Helper()
		got, out := e.do("POST", "/api/tickets", client, map[string]any{
			"title": "Jam", "description": "Paper jam", "category": "Hardware", "subcategory": sub,
		})
		if got != http.StatusCreated {
			t.Fatalf("create = %d; body=%s", got, out)
		}
		var tk Ticket
		if err := json.Unmarshal(out, &tk); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return tk
	}

	if tk := create("Printer"); tk.AssignedTo == nil || *tk.AssignedTo != printerTech.ID {
		t.Fatalf("Hardware/Printer assigned to %v, want specific rule assignee %v", tk.AssignedTo, printerTech.ID)
	}
	if tk := create("Monitor"); tk.AssignedTo == nil || *tk.AssignedTo != anyTech.ID {
		t.Fatalf("Hardware/Monitor assigned to %v, want category rule assignee %v", tk.AssignedTo, anyTech.ID)
	}
}
