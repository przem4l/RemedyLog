package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

// TestClaimsTrashPurgePG pins docs/usage.md "30 days, then purge": the purge
// removes a ticket trashed more than 30 days ago together with its comments
// and audit rows, and keeps a ticket trashed 29 days ago and a live one.
func TestClaimsTrashPurgePG(t *testing.T) {
	e := newPGEnv(t)
	client := e.user("client")

	trashedDaysAgo := func(days int) uuid.UUID {
		tk := e.ticket(ticketSpec{owner: client.ID, trashed: true})
		if _, err := e.db.Exec(`UPDATE tickets SET deleted_at = NOW() - make_interval(days => $2) WHERE id = $1`, tk.ID, days); err != nil {
			t.Fatalf("age trash: %v", err)
		}
		if _, err := e.db.Exec(`INSERT INTO ticket_comments (ticket_id, user_id, content) VALUES ($1, $2, 'c')`, tk.ID, client.ID); err != nil {
			t.Fatalf("comment: %v", err)
		}
		e.cfg.audit(context.Background(), tk.ID, client.ID, "TICKET_TRASHED")
		return tk.ID
	}
	expired := trashedDaysAgo(31)
	recent := trashedDaysAgo(29)
	live := e.ticket(ticketSpec{owner: client.ID}).ID

	e.cfg.purgeExpiredTrash(context.Background())

	count := func(table, column string, id uuid.UUID) int {
		t.Helper()
		var n int
		if err := e.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE `+column+` = $1`, id).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		return n
	}
	if n := count("tickets", "id", expired); n != 0 {
		t.Fatalf("ticket trashed 31 days ago still exists")
	}
	if n := count("ticket_comments", "ticket_id", expired) + count("audit_logs", "ticket_id", expired); n != 0 {
		t.Fatalf("purged ticket left %d comment or audit rows", n)
	}
	if count("tickets", "id", recent) != 1 || count("audit_logs", "ticket_id", recent) != 1 {
		t.Fatalf("ticket trashed 29 days ago was purged")
	}
	if count("tickets", "id", live) != 1 {
		t.Fatalf("live ticket was purged")
	}
}

// TestClaimsBulkTrashIsIndependentPG pins the bulk trash contract on the
// server side: bulk is a loop of single PUT /trash calls, so a 403 for one
// ticket (a junior's assigned ticket it does not own) leaves the others
// trashed, and that ticket untouched.
func TestClaimsBulkTrashIsIndependentPG(t *testing.T) {
	e := newPGEnv(t)
	junior := e.user("junior")
	client := e.user("client")

	first := e.ticket(ticketSpec{owner: junior.ID})
	assigned := e.ticket(ticketSpec{owner: client.ID, assignee: junior.ID})
	last := e.ticket(ticketSpec{owner: junior.ID})

	want := []int{http.StatusNoContent, http.StatusForbidden, http.StatusNoContent}
	for i, id := range []uuid.UUID{first.ID, assigned.ID, last.ID} {
		if got, out := e.do("PUT", "/api/tickets/"+id.String()+"/trash", junior, nil); got != want[i] {
			t.Fatalf("ticket %d: status = %d, want %d; %s", i, got, want[i], out)
		}
	}
	if !e.load(first.ID).DeletedAt.Valid || !e.load(last.ID).DeletedAt.Valid {
		t.Fatal("an allowed trash call was undone by the 403 in between")
	}
	if e.load(assigned.ID).DeletedAt.Valid {
		t.Fatal("assigned ticket without ownership was trashed")
	}
}
