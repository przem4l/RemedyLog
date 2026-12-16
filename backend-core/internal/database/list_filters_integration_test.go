package database

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// listFixture is one stored ticket for the list filter tests.
type listFixture struct {
	key         string
	title, desc string
	owner       uuid.UUID
	assignee    uuid.UUID // uuid.Nil = unassigned
	status      string
	priority    string
	category    string
	suspended   bool
	deadline    time.Duration // from base; 0 = NULL
	created     time.Duration // from base
	updated     time.Duration // from base
	deleted     time.Duration // from base; 0 = live
}

// insertListFixtures stores the fixtures and returns their ids by key.
func insertListFixtures(t *testing.T, db *sql.DB, queries *Queries, base time.Time, fixtures []listFixture) map[string]uuid.UUID {
	t.Helper()
	ctx := context.Background()
	ids := map[string]uuid.UUID{}
	for _, fx := range fixtures {
		tk, err := queries.CreateTicket(ctx, CreateTicketParams{
			Title: fx.title, Description: fx.desc, UserID: fx.owner, Category: fx.category, Priority: fx.priority,
		})
		if err != nil {
			t.Fatalf("create %s: %v", fx.key, err)
		}
		at := func(d time.Duration) sql.NullTime {
			if d == 0 {
				return sql.NullTime{}
			}
			return sql.NullTime{Time: base.Add(d), Valid: true}
		}
		var assignee uuid.NullUUID
		if fx.assignee != uuid.Nil {
			assignee = uuid.NullUUID{UUID: fx.assignee, Valid: true}
		}
		var suspendedAt sql.NullTime
		if fx.suspended {
			suspendedAt = sql.NullTime{Time: base, Valid: true}
		}
		if _, err := db.Exec(`UPDATE tickets SET assigned_to = $2, status = $3, is_suspended = $4, suspended_at = $5,
			sla_deadline = $6, created_at = $7, updated_at = $8, deleted_at = $9 WHERE id = $1`,
			tk.ID, assignee, fx.status, fx.suspended, suspendedAt, at(fx.deadline),
			base.Add(fx.created), base.Add(fx.updated), at(fx.deleted)); err != nil {
			t.Fatalf("shape %s: %v", fx.key, err)
		}
		ids[fx.key] = tk.ID
	}
	return ids
}

func setEmail(t *testing.T, db *sql.DB, id uuid.UUID, email string) {
	t.Helper()
	if _, err := db.Exec(`UPDATE users SET email = $2 WHERE id = $1`, id, email); err != nil {
		t.Fatalf("set email: %v", err)
	}
}

// listCase is one filter combination and the ids it must return, in order,
// before the query's scope and paging are applied.
type listCase struct {
	name   string
	filter GetAllTicketsParams // Limit/Offset: paging; 0 limit = 50
	order  []string
}

// expectedIDs keeps the keys of order that are in scope, then applies the
// case's paging.
func expectedIDs(ids map[string]uuid.UUID, order []string, scope []string, limit, offset int32) []uuid.UUID {
	var out []uuid.UUID
	for _, k := range order {
		if slices.Contains(scope, k) {
			out = append(out, ids[k])
		}
	}
	if int(offset) >= len(out) {
		return nil
	}
	out = out[offset:]
	if int(limit) < len(out) {
		out = out[:limit]
	}
	return out
}

func keysOf(ids map[string]uuid.UUID, got []uuid.UUID) []string {
	names := map[uuid.UUID]string{}
	for k, id := range ids {
		names[id] = k
	}
	out := make([]string, 0, len(got))
	for _, id := range got {
		if n, ok := names[id]; ok {
			out = append(out, n)
		} else {
			out = append(out, id.String())
		}
	}
	return out
}

func ticketIDs(tickets []Ticket) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(tickets))
	for _, tk := range tickets {
		out = append(out, tk.ID)
	}
	return out
}

// TestTicketListFilters runs every queue filter, the search, the sort orders
// and paging against the three live-list queries. Each case lists the
// matching tickets in order over all live tickets; per query the expected
// result is that list restricted to the query's scope, then paged. Trashed
// tickets never appear. The technician's scope has one ticket per branch of
// its predicate that the others would not admit (t6 only through user_id,
// t8 only through assigned_to, t1 only as unassigned Open), and t7, a live
// Open ticket of another owner and technician, stays out. t2 matches
// "printer" only by a description word, inside every scope.
func TestTicketListFilters(t *testing.T) {
	db, queries := openIntegrationDB(t)
	ctx := context.Background()
	alice, bob := CreateRandomUser(t, queries), CreateRandomUser(t, queries)
	tara := createStaffUser(t, db, queries, "junior")
	uma := createStaffUser(t, db, queries, "mid")
	base := time.Date(2030, time.May, 6, 12, 0, 0, 0, time.UTC)
	h := time.Hour

	ids := insertListFixtures(t, db, queries, base, []listFixture{
		{key: "t1", title: "Printer jam", desc: "paper stuck in tray", owner: alice.ID, status: "Open",
			priority: "High", category: "Hardware", deadline: 1 * h, created: 1 * h, updated: 10 * h},
		{key: "t2", title: "Word crash", desc: "word crashes on start, printer too", owner: alice.ID, assignee: tara.ID, status: "Open",
			priority: "Low", category: "Software", suspended: true, deadline: 3 * h, created: 2 * h, updated: 9 * h},
		{key: "t3", title: "VPN down", desc: "the printer is offline too", owner: bob.ID, assignee: uma.ID, status: "Solved",
			priority: "Critical", category: "Network", created: 3 * h, updated: 8 * h},
		{key: "t4", title: "Old monitor", desc: "flickers", owner: bob.ID, status: "Solved",
			priority: "Medium", category: "Hardware", deadline: 2 * h, created: 4 * h, updated: 7 * h},
		{key: "t5", title: "Server printer", desc: "toner", owner: bob.ID, assignee: tara.ID, status: "Open",
			priority: "Critical", category: "Hardware", deadline: 5 * h, created: 5 * h, updated: 6 * h},
		// Created by the technician, assigned to and solved by another one.
		{key: "t6", title: "Laptop dock", desc: "dock fails", owner: tara.ID, assignee: uma.ID, status: "Solved",
			priority: "Medium", category: "Software", created: 6 * h, updated: 5 * h},
		// Another owner, another technician, still Open.
		{key: "t7", title: "Badge reader", desc: "door badge", owner: bob.ID, assignee: uma.ID, status: "Open",
			priority: "Low", category: "Network", deadline: 4 * h, created: 7 * h, updated: 4 * h},
		// Solved by the technician.
		{key: "t8", title: "Mail sync", desc: "outlook stalls", owner: alice.ID, assignee: tara.ID, status: "Solved",
			priority: "High", category: "Software", created: 8 * h, updated: 3 * h},
		{key: "gone", title: "Printer trashed", desc: "printer", owner: alice.ID, assignee: tara.ID, status: "Open",
			priority: "Critical", category: "Hardware", created: 9 * h, updated: 11 * h, deleted: 1 * h},
	})

	viewer := uuid.NullUUID{UUID: tara.ID, Valid: true}
	f := func(mod func(*GetAllTicketsParams)) GetAllTicketsParams {
		p := GetAllTicketsParams{Assigned: "any", ViewerID: viewer, Sort: "newest"}
		mod(&p)
		return p
	}
	cases := []listCase{
		{"no filter, newest first", f(func(*GetAllTicketsParams) {}), []string{"t8", "t7", "t6", "t5", "t4", "t3", "t2", "t1"}},
		{"assigned=me", f(func(p *GetAllTicketsParams) { p.Assigned = "me" }), []string{"t8", "t5", "t2"}},
		{"assigned=none is the inbox: unassigned and Open", f(func(p *GetAllTicketsParams) { p.Assigned = "none" }), []string{"t1"}},
		{"assigned=<id>", f(func(p *GetAllTicketsParams) {
			p.Assigned, p.AssigneeID = "user", uuid.NullUUID{UUID: uma.ID, Valid: true}
		}), []string{"t7", "t6", "t3"}},
		{"owner filter", f(func(p *GetAllTicketsParams) { p.OwnerID = uuid.NullUUID{UUID: bob.ID, Valid: true} }), []string{"t7", "t5", "t4", "t3"}},
		{"suspended", f(func(p *GetAllTicketsParams) { p.Suspended = true }), []string{"t2"}},
		{"status", f(func(p *GetAllTicketsParams) { p.Status = "Solved" }), []string{"t8", "t6", "t4", "t3"}},
		// High is in every scope and leaves out other tickets there.
		{"priority", f(func(p *GetAllTicketsParams) { p.Priority = "High" }), []string{"t8", "t1"}},
		{"category", f(func(p *GetAllTicketsParams) { p.Category = "Hardware" }), []string{"t5", "t4", "t1"}},
		{"q matches title and a whole description word", f(func(p *GetAllTicketsParams) { p.Q, p.SearchDescription = "printer", true }),
			[]string{"t5", "t3", "t2", "t1"}},
		{"q without description search matches title only", f(func(p *GetAllTicketsParams) { p.Q = "printer" }), []string{"t5", "t1"}},
		{"q is a title substring but not a description word", f(func(p *GetAllTicketsParams) { p.Q, p.SearchDescription = "print", true }),
			[]string{"t5", "t1"}},
		{"q title match is case-insensitive", f(func(p *GetAllTicketsParams) { p.Q = "vpn" }), []string{"t3"}},
		{"facets combine", f(func(p *GetAllTicketsParams) { p.Category, p.Priority = "Hardware", "Critical" }), []string{"t5"}},
		{"sort sla, NULL last", f(func(p *GetAllTicketsParams) { p.Sort = "sla" }), []string{"t1", "t4", "t2", "t7", "t5", "t8", "t6", "t3"}},
		{"sort priority, ties newest first", f(func(p *GetAllTicketsParams) { p.Sort = "priority" }),
			[]string{"t5", "t3", "t8", "t1", "t6", "t4", "t7", "t2"}},
		{"sort updated", f(func(p *GetAllTicketsParams) { p.Sort = "updated" }), []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8"}},
		// One row after skipping one: rows are cut on both sides in every scope.
		{"limit and offset", f(func(p *GetAllTicketsParams) { p.Limit, p.Offset = 1, 1 }),
			[]string{"t8", "t7", "t6", "t5", "t4", "t3", "t2", "t1"}},
	}

	all := []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8"}
	type query struct {
		scope []string
		run   func(p GetAllTicketsParams) ([]Ticket, error)
	}
	queriesByName := map[string]query{
		"GetAllTickets": {all, func(p GetAllTicketsParams) ([]Ticket, error) { return queries.GetAllTickets(ctx, p) }},
		// Alice's own tickets.
		"GetTicketsForUser": {[]string{"t1", "t2", "t8"}, func(p GetAllTicketsParams) ([]Ticket, error) {
			return queries.GetTicketsForUser(ctx, GetTicketsForUserParams{UserID: alice.ID, Limit: p.Limit, Offset: p.Offset, Q: p.Q,
				SearchDescription: p.SearchDescription, Assigned: p.Assigned, ViewerID: p.ViewerID, AssigneeID: p.AssigneeID,
				Suspended: p.Suspended, Breached: p.Breached, Status: p.Status, Priority: p.Priority, Category: p.Category,
				OwnerID: p.OwnerID, Sort: p.Sort})
		}},
		// Tara's queue: created by her, assigned to her, or unassigned and Open.
		"GetTicketsForTechnician": {[]string{"t1", "t2", "t5", "t6", "t8"}, func(p GetAllTicketsParams) ([]Ticket, error) {
			return queries.GetTicketsForTechnician(ctx, GetTicketsForTechnicianParams{UserID: tara.ID, Limit: p.Limit, Offset: p.Offset, Q: p.Q,
				SearchDescription: p.SearchDescription, Assigned: p.Assigned, ViewerID: p.ViewerID, AssigneeID: p.AssigneeID,
				Suspended: p.Suspended, Breached: p.Breached, Status: p.Status, Priority: p.Priority, Category: p.Category,
				OwnerID: p.OwnerID, Sort: p.Sort})
		}},
	}
	for name, q := range queriesByName {
		for _, tc := range cases {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				p := tc.filter
				if p.Limit == 0 {
					p.Limit = 50
				}
				got, err := q.run(p)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				want := expectedIDs(ids, tc.order, q.scope, p.Limit, p.Offset)
				if !slices.Equal(ticketIDs(got), want) {
					t.Fatalf("got %v, want %v", keysOf(ids, ticketIDs(got)), keysOf(ids, want))
				}
			})
		}
	}
}

// TestTrashListFilters: the trash lists search the title, the owner's and
// the assignee's email, the ticket id and (for longer queries) description
// words, and apply the queue filters and the trash sort orders. Live
// tickets never appear. Alice's own trash has a match for every search
// clause and filter (d5: title, status, priority; d6: description word,
// ticket id, assigned=none), so each case gives her a non-empty result while
// Bob's matching tickets stay out of it.
func TestTrashListFilters(t *testing.T) {
	db, queries := openIntegrationDB(t)
	ctx := context.Background()
	alice, bob := CreateRandomUser(t, queries), CreateRandomUser(t, queries)
	tara := createStaffUser(t, db, queries, "junior")
	uma := createStaffUser(t, db, queries, "mid")
	setEmail(t, db, alice.ID, "alice@owner.test")
	setEmail(t, db, bob.ID, "bob@owner.test")
	setEmail(t, db, tara.ID, "tara@staff.test")
	setEmail(t, db, uma.ID, "uma@staff.test")
	base := time.Date(2030, time.May, 6, 12, 0, 0, 0, time.UTC)
	h := time.Hour

	ids := insertListFixtures(t, db, queries, base, []listFixture{
		{key: "d1", title: "Broken keyboard", desc: "keys", owner: alice.ID, assignee: tara.ID, status: "Open",
			priority: "Low", category: "Hardware", created: 1 * h, updated: 1 * h, deleted: 1 * h},
		{key: "d2", title: "Lost mouse", desc: "the dongle is gone", owner: bob.ID, status: "Solved",
			priority: "Critical", category: "Software", created: 2 * h, updated: 2 * h, deleted: 2 * h},
		{key: "d3", title: "Screen flicker", desc: "cable", owner: alice.ID, assignee: uma.ID, status: "Open", suspended: true,
			priority: "High", category: "Network", created: 3 * h, updated: 3 * h, deleted: 3 * h},
		{key: "d4", title: "Dead cable", desc: "cut", owner: bob.ID, status: "Open",
			priority: "Medium", category: "Hardware", created: 4 * h, updated: 4 * h, deleted: 4 * h},
		{key: "d5", title: "Mouse wheel stuck", desc: "scroll", owner: alice.ID, status: "Solved",
			priority: "Critical", category: "Software", created: 5 * h, updated: 5 * h, deleted: 5 * h},
		{key: "d6", title: "Headset noise", desc: "usb dongle hum", owner: alice.ID, status: "Open",
			priority: "Medium", category: "Hardware", created: 6 * h, updated: 6 * h, deleted: 6 * h},
		{key: "live", title: "Lost mouse live", desc: "dongle", owner: alice.ID, assignee: tara.ID, status: "Open",
			priority: "Critical", category: "Hardware", created: 7 * h, updated: 7 * h},
	})
	// A fragment of d6's id that no other id contains.
	idFragment := ids["d6"].String()[:8]
	for k, id := range ids {
		if k != "d6" && strings.Contains(id.String(), idFragment) {
			t.Fatalf("id fragment %s is not unique", idFragment)
		}
	}

	viewer := uuid.NullUUID{UUID: tara.ID, Valid: true}
	f := func(mod func(*GetAllTicketsParams)) GetAllTicketsParams {
		p := GetAllTicketsParams{Assigned: "any", ViewerID: viewer, Sort: "deleted"}
		mod(&p)
		return p
	}
	cases := []listCase{
		{"no filter, most recently trashed first", f(func(*GetAllTicketsParams) {}), []string{"d6", "d5", "d4", "d3", "d2", "d1"}},
		{"q owner email", f(func(p *GetAllTicketsParams) { p.Q = "alice@" }), []string{"d6", "d5", "d3", "d1"}},
		{"q another owner's email", f(func(p *GetAllTicketsParams) { p.Q = "bob@" }), []string{"d4", "d2"}},
		{"q assignee email", f(func(p *GetAllTicketsParams) { p.Q = "tara@" }), []string{"d1"}},
		{"q ticket id", f(func(p *GetAllTicketsParams) { p.Q = idFragment }), []string{"d6"}},
		{"q title", f(func(p *GetAllTicketsParams) { p.Q = "MOUSE" }), []string{"d5", "d2"}},
		{"q description word", f(func(p *GetAllTicketsParams) { p.Q, p.SearchDescription = "dongle", true }), []string{"d6", "d2"}},
		{"q description word needs description search", f(func(p *GetAllTicketsParams) { p.Q = "dongle" }), nil},
		{"assigned=me", f(func(p *GetAllTicketsParams) { p.Assigned = "me" }), []string{"d1"}},
		{"assigned=none: unassigned and Open", f(func(p *GetAllTicketsParams) { p.Assigned = "none" }), []string{"d6", "d4"}},
		{"assigned=<id>", f(func(p *GetAllTicketsParams) {
			p.Assigned, p.AssigneeID = "user", uuid.NullUUID{UUID: uma.ID, Valid: true}
		}), []string{"d3"}},
		{"suspended", f(func(p *GetAllTicketsParams) { p.Suspended = true }), []string{"d3"}},
		{"status", f(func(p *GetAllTicketsParams) { p.Status = "Solved" }), []string{"d5", "d2"}},
		{"priority", f(func(p *GetAllTicketsParams) { p.Priority = "Critical" }), []string{"d5", "d2"}},
		{"category", f(func(p *GetAllTicketsParams) { p.Category = "Hardware" }), []string{"d6", "d4", "d1"}},
		{"sort purge: oldest trashed first", f(func(p *GetAllTicketsParams) { p.Sort = "purge" }), []string{"d1", "d2", "d3", "d4", "d5", "d6"}},
		{"sort priority, ties most recently trashed first", f(func(p *GetAllTicketsParams) { p.Sort = "priority" }),
			[]string{"d5", "d2", "d3", "d6", "d4", "d1"}},
		{"limit and offset", f(func(p *GetAllTicketsParams) { p.Limit, p.Offset = 2, 1 }), []string{"d6", "d5", "d4", "d3", "d2", "d1"}},
	}

	type query struct {
		scope []string
		run   func(p GetAllTicketsParams) ([]Ticket, error)
	}
	queriesByName := map[string]query{
		"GetAllDeletedTickets": {[]string{"d1", "d2", "d3", "d4", "d5", "d6"}, func(p GetAllTicketsParams) ([]Ticket, error) {
			return queries.GetAllDeletedTickets(ctx, GetAllDeletedTicketsParams{Limit: p.Limit, Offset: p.Offset, Q: p.Q,
				SearchDescription: p.SearchDescription, Assigned: p.Assigned, ViewerID: p.ViewerID, AssigneeID: p.AssigneeID,
				Suspended: p.Suspended, Status: p.Status, Priority: p.Priority, Category: p.Category, Sort: p.Sort})
		}},
		// Alice's own trash.
		"GetDeletedTicketsForUser": {[]string{"d1", "d3", "d5", "d6"}, func(p GetAllTicketsParams) ([]Ticket, error) {
			return queries.GetDeletedTicketsForUser(ctx, GetDeletedTicketsForUserParams{UserID: alice.ID, Limit: p.Limit, Offset: p.Offset, Q: p.Q,
				SearchDescription: p.SearchDescription, Assigned: p.Assigned, ViewerID: p.ViewerID, AssigneeID: p.AssigneeID,
				Suspended: p.Suspended, Status: p.Status, Priority: p.Priority, Category: p.Category, Sort: p.Sort})
		}},
	}
	for name, q := range queriesByName {
		for _, tc := range cases {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				p := tc.filter
				if p.Limit == 0 {
					p.Limit = 50
				}
				got, err := q.run(p)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				want := expectedIDs(ids, tc.order, q.scope, p.Limit, p.Offset)
				if !slices.Equal(ticketIDs(got), want) {
					t.Fatalf("got %v, want %v", keysOf(ids, ticketIDs(got)), keysOf(ids, want))
				}
			})
		}
	}
}
