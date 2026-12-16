package database

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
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
// non-terminal, not suspended, sla_deadline set and in the past.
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
	_ = newTicket("in progress no deadline", "Open", sql.NullTime{}, false)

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

// guardRow is the stored state of a fixture ticket for TestConditionalUpdateGuards.
type guardRow struct {
	assignee  string // "", "tech" or "other"
	status    string // "" = Open
	suspended bool
	deleted   bool
}

// TestConditionalUpdateGuards walks the guard parts of every conditional
// ticket UPDATE: per query, one row where every guard part holds (the update
// applies) and one row per guard part where exactly that part fails (no row
// matches and the stored row is unchanged). The CAS columns of the SLA
// updates are covered by TestSuspendedAtCompareAndSet, the terminal status
// of TransferAssignedTicket by TestTransferAssignedTicketSkipsTerminal.
func TestConditionalUpdateGuards(t *testing.T) {
	db, queries := openIntegrationDB(t)
	ctx := context.Background()
	owner := CreateRandomUser(t, queries)
	stranger := CreateRandomUser(t, queries)
	users := map[string]uuid.UUID{
		"tech":  createStaffUser(t, db, queries, "junior").ID,
		"other": createStaffUser(t, db, queries, "mid").ID,
	}
	third := uuid.NullUUID{UUID: createStaffUser(t, db, queries, "senior").ID, Valid: true}
	tech := uuid.NullUUID{UUID: users["tech"], Valid: true}
	newDeadline := sql.NullTime{Time: time.Date(2031, time.March, 3, 12, 0, 0, 0, time.UTC), Valid: true}

	shape := func(t *testing.T, r guardRow) Ticket {
		t.Helper()
		ticket, err := queries.CreateTicket(ctx, CreateTicketParams{
			Title: "guard", Description: "d", UserID: owner.ID, Category: "Hardware", Priority: "Medium",
			SlaDeadline: sql.NullTime{Time: time.Date(2031, time.March, 3, 10, 0, 0, 0, time.UTC), Valid: true},
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		var assignee uuid.NullUUID
		if r.assignee != "" {
			assignee = uuid.NullUUID{UUID: users[r.assignee], Valid: true}
		}
		if r.status == "" {
			r.status = "Open"
		}
		var suspendedAt, deletedAt sql.NullTime
		if r.suspended {
			suspendedAt = sql.NullTime{Time: time.Date(2031, time.March, 2, 9, 0, 0, 0, time.UTC), Valid: true}
		}
		if r.deleted {
			deletedAt = sql.NullTime{Time: time.Now(), Valid: true}
		}
		// updated_at is set in the past so an applied update, which writes
		// NOW(), always moves it forward.
		if _, err := db.Exec(`UPDATE tickets SET assigned_to = $2, status = $3, is_suspended = $4, suspended_at = $5, deleted_at = $6,
			updated_at = $7 WHERE id = $1`,
			ticket.ID, assignee, r.status, r.suspended, suspendedAt, deletedAt, time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatalf("shape: %v", err)
		}
		got, err := queries.GetTicketById(ctx, ticket.ID)
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		return got
	}

	// call runs the query against the row as read; the CAS parameters echo
	// the read values so only the guard under test can fail.
	type call func(tk Ticket) error
	one := func(_ Ticket, err error) error { return err }
	calls := map[string]call{
		"AssignTicket": func(tk Ticket) error {
			return one(queries.AssignTicket(ctx, AssignTicketParams{ID: tk.ID, AssignedTo: tech}))
		},
		"SuspendTicket": func(tk Ticket) error {
			return one(queries.SuspendTicket(ctx, SuspendTicketParams{ID: tk.ID, AssignedTo: tech}))
		},
		"ResumeTicket": func(tk Ticket) error {
			return one(queries.ResumeTicket(ctx, ResumeTicketParams{ID: tk.ID, AssignedTo: tech, SlaDeadline: newDeadline,
				ExpectedSuspendedAt: tk.SuspendedAt, ExpectedSlaDeadline: tk.SlaDeadline}))
		},
		"UnassignTicketOwner": func(tk Ticket) error {
			return one(queries.UnassignTicketOwner(ctx, UnassignTicketOwnerParams{ID: tk.ID, AssignedTo: tech, SlaDeadline: newDeadline,
				ExpectedSuspendedAt: tk.SuspendedAt, ExpectedSlaDeadline: tk.SlaDeadline}))
		},
		"UnassignTicketAdmin": func(tk Ticket) error {
			return one(queries.UnassignTicketAdmin(ctx, UnassignTicketAdminParams{ID: tk.ID, SlaDeadline: newDeadline,
				ExpectedSuspendedAt: tk.SuspendedAt, ExpectedSlaDeadline: tk.SlaDeadline}))
		},
		"ForceAssignTicket": func(tk Ticket) error {
			return one(queries.ForceAssignTicket(ctx, ForceAssignTicketParams{ID: tk.ID, AssignedTo: third, SlaDeadline: newDeadline,
				ExpectedSuspendedAt: tk.SuspendedAt, ExpectedSlaDeadline: tk.SlaDeadline}))
		},
		"TransferAssignedTicket": func(tk Ticket) error {
			return one(queries.TransferAssignedTicket(ctx, TransferAssignedTicketParams{ID: tk.ID, AssignedTo: third, FromUser: tech,
				SlaDeadline: newDeadline, ExpectedSuspendedAt: tk.SuspendedAt, ExpectedSlaDeadline: tk.SlaDeadline}))
		},
		"ResolveTicket": func(tk Ticket) error {
			return one(queries.ResolveTicket(ctx, ResolveTicketParams{ID: tk.ID, AssignedTo: tech}))
		},
		"ClientApproveTicket": func(tk Ticket) error {
			return one(queries.ClientApproveTicket(ctx, ClientApproveTicketParams{ID: tk.ID, UserID: owner.ID}))
		},
		"ClientApproveTicket by another user": func(tk Ticket) error {
			return one(queries.ClientApproveTicket(ctx, ClientApproveTicketParams{ID: tk.ID, UserID: stranger.ID}))
		},
		"CloseTicket": func(tk Ticket) error {
			return one(queries.CloseTicket(ctx, tk.ID))
		},
		"SoftDeleteTicket": func(tk Ticket) error {
			return one(queries.SoftDeleteTicket(ctx, SoftDeleteTicketParams{ID: tk.ID, DeletedBy: uuid.NullUUID{UUID: owner.ID, Valid: true}}))
		},
		"RestoreTicket": func(tk Ticket) error {
			return one(queries.RestoreTicket(ctx, tk.ID))
		},
	}

	terminal := []string{"Solved", "Client Approved", "Closed"}
	type guardCase struct {
		name    string
		query   string
		row     guardRow
		applies bool
	}
	var cases []guardCase
	ok := func(query string, row guardRow) {
		cases = append(cases, guardCase{query + " applies", query, row, true})
	}
	refused := func(query, guard string, row guardRow) {
		cases = append(cases, guardCase{query + " refused: " + guard, query, row, false})
	}
	refusedTerminal := func(query string, row guardRow) {
		for _, s := range terminal {
			r := row
			r.status = s
			refused(query, "status "+s, r)
		}
	}
	deleted := func(r guardRow) guardRow { r.deleted = true; return r }

	running := guardRow{assignee: "tech"}
	paused := guardRow{assignee: "tech", suspended: true}
	unassigned := guardRow{}

	ok("AssignTicket", unassigned)
	refused("AssignTicket", "already assigned", guardRow{assignee: "other"})
	refused("AssignTicket", "deleted", deleted(unassigned))

	ok("SuspendTicket", running)
	refused("SuspendTicket", "assigned to another user", guardRow{assignee: "other"})
	refused("SuspendTicket", "already suspended", paused)
	refusedTerminal("SuspendTicket", running)
	refused("SuspendTicket", "deleted", deleted(running))

	ok("ResumeTicket", paused)
	refused("ResumeTicket", "assigned to another user", guardRow{assignee: "other", suspended: true})
	refused("ResumeTicket", "not suspended", running)
	refused("ResumeTicket", "deleted", deleted(paused))

	ok("UnassignTicketOwner", running)
	refused("UnassignTicketOwner", "moved to another user", guardRow{assignee: "other"})
	refusedTerminal("UnassignTicketOwner", running)
	refused("UnassignTicketOwner", "deleted", deleted(running))

	ok("UnassignTicketAdmin", running)
	refused("UnassignTicketAdmin", "unassigned", unassigned)
	refusedTerminal("UnassignTicketAdmin", running)
	refused("UnassignTicketAdmin", "deleted", deleted(running))

	ok("ForceAssignTicket", running)
	refusedTerminal("ForceAssignTicket", running)
	refused("ForceAssignTicket", "deleted", deleted(running))

	ok("TransferAssignedTicket", running)
	refused("TransferAssignedTicket", "from_user mismatch", guardRow{assignee: "other"})
	refused("TransferAssignedTicket", "deleted", deleted(running))

	ok("ResolveTicket", running)
	refused("ResolveTicket", "assigned to another user", guardRow{assignee: "other"})
	refusedTerminal("ResolveTicket", running)
	refused("ResolveTicket", "suspended", paused)
	refused("ResolveTicket", "deleted", deleted(running))

	solved := guardRow{assignee: "tech", status: "Solved"}
	ok("ClientApproveTicket", solved)
	refused("ClientApproveTicket by another user", "user_id is not the owner", solved)
	for _, s := range []string{"Open", "Client Approved", "Closed"} {
		refused("ClientApproveTicket", "status "+s, guardRow{assignee: "tech", status: s})
	}
	refused("ClientApproveTicket", "deleted", deleted(solved))

	approved := guardRow{assignee: "tech", status: "Client Approved"}
	ok("CloseTicket", approved)
	for _, s := range []string{"Open", "Solved", "Closed"} {
		refused("CloseTicket", "status "+s, guardRow{assignee: "tech", status: s})
	}
	refused("CloseTicket", "deleted", deleted(approved))

	ok("SoftDeleteTicket", running)
	refused("SoftDeleteTicket", "already deleted", deleted(running))

	ok("RestoreTicket", deleted(running))
	refused("RestoreTicket", "not deleted", running)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := shape(t, tc.row)
			err := calls[tc.query](before)
			after, lerr := queries.GetTicketById(ctx, before.ID)
			if lerr != nil {
				t.Fatalf("reload: %v", lerr)
			}
			if tc.applies {
				if err != nil {
					t.Fatalf("error = %v, want the update to apply", err)
				}
				if !after.UpdatedAt.After(before.UpdatedAt) {
					t.Fatalf("updated_at %v not advanced: row not written", after.UpdatedAt)
				}
				return
			}
			if !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("error = %v, want sql.ErrNoRows", err)
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("refused update changed the row:\nbefore %+v\nafter  %+v", before, after)
			}
		})
	}

	// UpdateTicketSLADeadline is :exec, so a refused update is visible only
	// as an unchanged row. Its filter matches
	// ListUnassignedActiveTicketsByPriority.
	t.Run("UpdateTicketSLADeadline", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			row     guardRow
			applies bool
		}{
			{"applies", unassigned, true},
			{"refused: assigned", running, false},
			{"refused: status Solved", guardRow{status: "Solved"}, false},
			{"refused: status Client Approved", guardRow{status: "Client Approved"}, false},
			{"refused: status Closed", guardRow{status: "Closed"}, false},
			{"refused: deleted", deleted(unassigned), false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				before := shape(t, tc.row)
				if err := queries.UpdateTicketSLADeadline(ctx, UpdateTicketSLADeadlineParams{ID: before.ID, SlaDeadline: newDeadline}); err != nil {
					t.Fatalf("update: %v", err)
				}
				after, err := queries.GetTicketById(ctx, before.ID)
				if err != nil {
					t.Fatalf("reload: %v", err)
				}
				if tc.applies {
					if !after.SlaDeadline.Time.Equal(newDeadline.Time) {
						t.Fatalf("sla_deadline = %v, want %v", after.SlaDeadline.Time, newDeadline.Time)
					}
					return
				}
				if !reflect.DeepEqual(before, after) {
					t.Fatalf("refused update changed the row:\nbefore %+v\nafter  %+v", before, after)
				}
			})
		}
	})
}

// TestHandoverStatusGuards: both handover status updates change only a
// Pending handover; a resolved one keeps its status.
func TestHandoverStatusGuards(t *testing.T) {
	db, queries := openIntegrationDB(t)
	ctx := context.Background()
	owner := CreateRandomUser(t, queries)
	from := createStaffUser(t, db, queries, "junior")
	to := createStaffUser(t, db, queries, "mid")
	ticket := CreateRandomTicket(t, queries, owner.ID)

	updates := map[string]func(id uuid.UUID, status string) (TicketHandover, error){
		"UpdateHandoverStatus": func(id uuid.UUID, status string) (TicketHandover, error) {
			return queries.UpdateHandoverStatus(ctx, UpdateHandoverStatusParams{ID: id, Status: status})
		},
		"UpdateHandoverStatusAdmin": func(id uuid.UUID, status string) (TicketHandover, error) {
			return queries.UpdateHandoverStatusAdmin(ctx, UpdateHandoverStatusAdminParams{ID: id, Status: status})
		},
	}
	for name, update := range updates {
		for _, stored := range []string{"Pending", "Accepted", "Rejected", "Cancelled"} {
			t.Run(name+" from "+stored, func(t *testing.T) {
				h, err := queries.CreateHandover(ctx, CreateHandoverParams{ID: uuid.New(), TicketID: ticket.ID, FromUser: from.ID, ToUser: to.ID})
				if err != nil {
					t.Fatalf("create handover: %v", err)
				}
				if _, err := db.Exec(`UPDATE ticket_handovers SET status = $2 WHERE id = $1`, h.ID, stored); err != nil {
					t.Fatalf("set status: %v", err)
				}
				before, _ := queries.GetHandover(ctx, h.ID)
				// Accepting an Accepted handover is refused too: the guard is
				// on the stored status, not on a change.
				_, err = update(h.ID, "Accepted")
				after, _ := queries.GetHandover(ctx, h.ID)
				if stored == "Pending" {
					if err != nil || after.Status != "Accepted" {
						t.Fatalf("update = %v, status %q; want Accepted", err, after.Status)
					}
					return
				}
				if !errors.Is(err, sql.ErrNoRows) {
					t.Fatalf("error = %v, want sql.ErrNoRows", err)
				}
				if !reflect.DeepEqual(before, after) {
					t.Fatalf("refused update changed the handover:\nbefore %+v\nafter  %+v", before, after)
				}
			})
		}
	}
}
