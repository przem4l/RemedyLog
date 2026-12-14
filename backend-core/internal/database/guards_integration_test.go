package database

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func createStaffUser(t *testing.T, db *sql.DB, queries *Queries, role string) User {
	t.Helper()
	u := CreateRandomUser(t, queries)
	if _, err := db.Exec(`UPDATE users SET role = $2 WHERE id = $1`, u.ID, role); err != nil {
		t.Fatalf("set role: %v", err)
	}
	u.Role = role
	return u
}

// TestBreachedFilterExcludesTerminalTickets pins the queue "breached" filter
// to the capacity analytics definition on every list query that carries it:
// non-terminal, not suspended, sla_deadline in the past.
func TestBreachedFilterExcludesTerminalTickets(t *testing.T) {
	db, queries := openIntegrationDB(t)
	ctx := context.Background()
	owner := CreateRandomUser(t, queries)
	tech := createStaffUser(t, db, queries, "junior")
	assignee := uuid.NullUUID{UUID: tech.ID, Valid: true}
	past := sql.NullTime{Time: time.Now().Add(-2 * time.Hour), Valid: true}
	future := sql.NullTime{Time: time.Now().Add(2 * time.Hour), Valid: true}

	newTicket := func(title, status string, deadline sql.NullTime, suspended bool) Ticket {
		t.Helper()
		ticket, err := queries.CreateTicket(ctx, CreateTicketParams{
			Title: title, Description: "breached fixture", UserID: owner.ID,
			Category: "Hardware", Priority: "High", SlaDeadline: deadline, AssignedTo: assignee,
		})
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		if _, err := db.Exec(`UPDATE tickets SET status = $2, is_suspended = $3 WHERE id = $1`, ticket.ID, status, suspended); err != nil {
			t.Fatalf("shape %s: %v", title, err)
		}
		return ticket
	}

	inProgress := newTicket("in progress overdue", "Open", past, false)
	_ = newTicket("solved overdue", "Solved", past, false)
	_ = newTicket("client approved overdue", "Client Approved", past, false)
	_ = newTicket("closed overdue", "Closed", past, false)
	_ = newTicket("suspended overdue", "Open", past, true)
	_ = newTicket("in progress not due", "Open", future, false)

	lists := map[string]func() ([]Ticket, error){
		"GetAllTickets": func() ([]Ticket, error) {
			return queries.GetAllTickets(ctx, GetAllTicketsParams{Limit: 50, Assigned: "any", Breached: true, Sort: "newest"})
		},
		"GetTicketsForUser": func() ([]Ticket, error) {
			return queries.GetTicketsForUser(ctx, GetTicketsForUserParams{UserID: owner.ID, Limit: 50, Assigned: "any", Breached: true, Sort: "newest"})
		},
		"GetTicketsForTechnician": func() ([]Ticket, error) {
			return queries.GetTicketsForTechnician(ctx, GetTicketsForTechnicianParams{UserID: tech.ID, Limit: 50, Assigned: "any", Breached: true, Sort: "newest"})
		},
	}
	for name, list := range lists {
		t.Run(name, func(t *testing.T) {
			got, err := list()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			titles := make([]string, 0, len(got))
			for _, tk := range got {
				titles = append(titles, tk.Title)
			}
			if len(got) != 1 || got[0].ID != inProgress.ID {
				t.Fatalf("breached = %v, want only %q", titles, inProgress.Title)
			}
		})
	}
}

// TestTransferAssignedTicketSkipsTerminal pins the status guard on the
// handover transfer: a resolved ticket is never moved.
func TestTransferAssignedTicketSkipsTerminal(t *testing.T) {
	db, queries := openIntegrationDB(t)
	ctx := context.Background()
	owner := CreateRandomUser(t, queries)
	from := createStaffUser(t, db, queries, "junior")
	to := createStaffUser(t, db, queries, "mid")

	for _, status := range []string{"Solved", "Client Approved", "Closed"} {
		t.Run(status, func(t *testing.T) {
			ticket, err := queries.CreateTicket(ctx, CreateTicketParams{
				Title: "transfer " + status, Description: "d", UserID: owner.ID, Category: "Hardware",
				Priority: "Low", AssignedTo: uuid.NullUUID{UUID: from.ID, Valid: true},
			})
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			if _, err := db.Exec(`UPDATE tickets SET status = $2 WHERE id = $1`, ticket.ID, status); err != nil {
				t.Fatalf("set status: %v", err)
			}
			_, err = queries.TransferAssignedTicket(ctx, TransferAssignedTicketParams{
				AssignedTo: uuid.NullUUID{UUID: to.ID, Valid: true},
				ID:         ticket.ID,
				FromUser:   uuid.NullUUID{UUID: from.ID, Valid: true},
			})
			if !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("transfer error = %v, want sql.ErrNoRows", err)
			}
			after, _ := queries.GetTicketById(ctx, ticket.ID)
			if after.AssignedTo.UUID != from.ID {
				t.Fatalf("assignee = %v, want unchanged %v", after.AssignedTo.UUID, from.ID)
			}
		})
	}

	t.Run("Open ticket still transfers", func(t *testing.T) {
		ticket, err := queries.CreateTicket(ctx, CreateTicketParams{
			Title: "transfer open", Description: "d", UserID: owner.ID, Category: "Hardware",
			Priority: "Low", AssignedTo: uuid.NullUUID{UUID: from.ID, Valid: true},
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		moved, err := queries.TransferAssignedTicket(ctx, TransferAssignedTicketParams{
			AssignedTo: uuid.NullUUID{UUID: to.ID, Valid: true},
			ID:         ticket.ID,
			FromUser:   uuid.NullUUID{UUID: from.ID, Valid: true},
		})
		if err != nil || moved.AssignedTo.UUID != to.ID {
			t.Fatalf("transfer = %v, %v; want moved to %v", moved.AssignedTo, err, to.ID)
		}
	})
}

// TestDeleteTicketOnlyRemovesTrashed pins the hard-delete guard: a live
// ticket is never hard-deleted.
func TestDeleteTicketOnlyRemovesTrashed(t *testing.T) {
	db, queries := openIntegrationDB(t)
	ctx := context.Background()
	owner := CreateRandomUser(t, queries)

	live := CreateRandomTicket(t, queries, owner.ID)
	rows, err := queries.DeleteTicket(ctx, live.ID)
	if err != nil {
		t.Fatalf("delete live: %v", err)
	}
	if rows != 0 {
		t.Fatalf("live ticket delete affected %d rows, want 0", rows)
	}
	if _, err := queries.GetTicketById(ctx, live.ID); err != nil {
		t.Fatalf("live ticket gone: %v", err)
	}

	trashed := CreateRandomTicket(t, queries, owner.ID)
	if _, err := db.Exec(`UPDATE tickets SET deleted_at = NOW() WHERE id = $1`, trashed.ID); err != nil {
		t.Fatalf("trash: %v", err)
	}
	rows, err = queries.DeleteTicket(ctx, trashed.ID)
	if err != nil || rows != 1 {
		t.Fatalf("trashed delete = %d, %v; want 1 row", rows, err)
	}
}

// TestGetAllRoutingRulesOrder pins the order selectAutoAssignee walks: for a
// category, the category+subcategory rule comes before the category-only
// rule, whatever the insertion order; ties by created_at, then id.
func TestGetAllRoutingRulesOrder(t *testing.T) {
	db, queries := openIntegrationDB(t)
	ctx := context.Background()
	tech := createStaffUser(t, db, queries, "junior")

	mk := func(category string, sub sql.NullString) RoutingRule {
		t.Helper()
		r, err := queries.CreateRoutingRule(ctx, CreateRoutingRuleParams{ID: uuid.New(), Category: category, Subcategory: sub, AssignedTo: tech.ID})
		if err != nil {
			t.Fatalf("create rule: %v", err)
		}
		return r
	}
	sub := func(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }

	// Category-only rules are inserted first, so heap order alone would list
	// them first.
	hwAny := mk("Hardware", sql.NullString{})
	swAny := mk("Software", sql.NullString{})
	hwPrinter := mk("Hardware", sub("Printer"))
	swWord := mk("Software", sub("Word"))

	rules, err := queries.GetAllRoutingRules(ctx)
	if err != nil {
		t.Fatalf("GetAllRoutingRules: %v", err)
	}
	pos := map[uuid.UUID]int{}
	for i, r := range rules {
		pos[r.ID] = i
	}
	if pos[hwPrinter.ID] > pos[hwAny.ID] {
		t.Errorf("Hardware/Printer at %d after Hardware/* at %d", pos[hwPrinter.ID], pos[hwAny.ID])
	}
	if pos[swWord.ID] > pos[swAny.ID] {
		t.Errorf("Software/Word at %d after Software/* at %d", pos[swWord.ID], pos[swAny.ID])
	}
}

// TestSuspendedAtCompareAndSet pins the compare-and-set on suspended_at and
// sla_deadline for resume, both unassign variants, transfer and force-assign:
// the new sla_deadline is computed from the suspended_at and sla_deadline the
// handler read, so the update must match no row when either changed in
// between (a resume and re-suspend changes suspended_at; a suspend and resume
// leaves it NULL but extends sla_deadline).
func TestSuspendedAtCompareAndSet(t *testing.T) {
	db, queries := openIntegrationDB(t)
	ctx := context.Background()
	owner := CreateRandomUser(t, queries)
	tech := createStaffUser(t, db, queries, "junior")
	assignee := uuid.NullUUID{UUID: tech.ID, Valid: true}
	other := uuid.NullUUID{UUID: createStaffUser(t, db, queries, "mid").ID, Valid: true}
	newDeadline := sql.NullTime{Time: time.Now().Add(8 * time.Hour), Valid: true}

	suspendedTicket := func(t *testing.T) Ticket {
		t.Helper()
		ticket, err := queries.CreateTicket(ctx, CreateTicketParams{
			Title: "cas", Description: "d", UserID: owner.ID, Category: "Hardware", Priority: "Low",
			SlaDeadline: sql.NullTime{Time: time.Now().Add(time.Hour), Valid: true}, AssignedTo: assignee,
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		suspended, err := queries.SuspendTicket(ctx, SuspendTicketParams{ID: ticket.ID, AssignedTo: assignee})
		if err != nil {
			t.Fatalf("suspend: %v", err)
		}
		return suspended
	}
	stale := func(read sql.NullTime) sql.NullTime {
		return sql.NullTime{Time: read.Time.Add(-time.Minute), Valid: true}
	}

	type op func(id uuid.UUID, suspendedAt, deadline sql.NullTime) (Ticket, error)
	ops := map[string]op{
		"ResumeTicket": func(id uuid.UUID, suspendedAt, deadline sql.NullTime) (Ticket, error) {
			return queries.ResumeTicket(ctx, ResumeTicketParams{ID: id, AssignedTo: assignee, SlaDeadline: newDeadline,
				ExpectedSuspendedAt: suspendedAt, ExpectedSlaDeadline: deadline})
		},
		"UnassignTicketOwner": func(id uuid.UUID, suspendedAt, deadline sql.NullTime) (Ticket, error) {
			return queries.UnassignTicketOwner(ctx, UnassignTicketOwnerParams{ID: id, AssignedTo: assignee, SlaDeadline: newDeadline,
				ExpectedSuspendedAt: suspendedAt, ExpectedSlaDeadline: deadline})
		},
		"UnassignTicketAdmin": func(id uuid.UUID, suspendedAt, deadline sql.NullTime) (Ticket, error) {
			return queries.UnassignTicketAdmin(ctx, UnassignTicketAdminParams{ID: id, SlaDeadline: newDeadline,
				ExpectedSuspendedAt: suspendedAt, ExpectedSlaDeadline: deadline})
		},
		"TransferAssignedTicket": func(id uuid.UUID, suspendedAt, deadline sql.NullTime) (Ticket, error) {
			return queries.TransferAssignedTicket(ctx, TransferAssignedTicketParams{ID: id, AssignedTo: other, FromUser: assignee, SlaDeadline: newDeadline,
				ExpectedSuspendedAt: suspendedAt, ExpectedSlaDeadline: deadline})
		},
		"ForceAssignTicket": func(id uuid.UUID, suspendedAt, deadline sql.NullTime) (Ticket, error) {
			return queries.ForceAssignTicket(ctx, ForceAssignTicketParams{ID: id, AssignedTo: other, SlaDeadline: newDeadline,
				ExpectedSuspendedAt: suspendedAt, ExpectedSlaDeadline: deadline})
		},
	}
	for name, run := range ops {
		refused := func(t *testing.T, ticket Ticket, suspendedAt, deadline sql.NullTime) {
			t.Helper()
			if _, err := run(ticket.ID, suspendedAt, deadline); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("error = %v, want sql.ErrNoRows", err)
			}
			after, _ := queries.GetTicketById(ctx, ticket.ID)
			if !after.IsSuspended || !after.SlaDeadline.Time.Equal(ticket.SlaDeadline.Time) {
				t.Fatalf("ticket changed: %+v", after)
			}
		}
		t.Run(name+" with a stale suspended_at matches no row", func(t *testing.T) {
			ticket := suspendedTicket(t)
			refused(t, ticket, stale(ticket.SuspendedAt), ticket.SlaDeadline)
		})
		t.Run(name+" with a stale sla_deadline matches no row", func(t *testing.T) {
			ticket := suspendedTicket(t)
			refused(t, ticket, ticket.SuspendedAt, stale(ticket.SlaDeadline))
		})
		t.Run(name+" with the read suspended_at and sla_deadline applies", func(t *testing.T) {
			ticket := suspendedTicket(t)
			got, err := run(ticket.ID, ticket.SuspendedAt, ticket.SlaDeadline)
			if err != nil {
				t.Fatalf("error = %v", err)
			}
			if got.IsSuspended || got.SuspendedAt.Valid || got.SlaDeadline.Time.Sub(newDeadline.Time).Abs() > time.Millisecond {
				t.Fatalf("result = %+v", got)
			}
		})
	}

	t.Run("UnassignTicketAdmin on a running ticket expects NULL", func(t *testing.T) {
		ticket, err := queries.CreateTicket(ctx, CreateTicketParams{
			Title: "cas running", Description: "d", UserID: owner.ID, Category: "Hardware", Priority: "Low", AssignedTo: assignee,
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if _, err := queries.UnassignTicketAdmin(ctx, UnassignTicketAdminParams{ID: ticket.ID, SlaDeadline: newDeadline}); err != nil {
			t.Fatalf("unassign running: %v", err)
		}
		if _, err := queries.UnassignTicketAdmin(ctx, UnassignTicketAdminParams{ID: ticket.ID, SlaDeadline: newDeadline}); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("unassign of an unassigned ticket error = %v, want sql.ErrNoRows", err)
		}
	})
}
