package main

import (
	"database/sql"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

// rbacMatrixRows is the endpoint access matrix. docs/architecture.md
// ("Endpoint access matrix") describes the same rules; keep them in step.
// TestRBACMatrixCoversEveryRoute fails if a route in SetupRouter has no row.
func rbacMatrixRows() []matrixRow {
	type check = func(*testing.T, *matrixFix, matrixRes)
	r := func(route, caller, name string, want int, req func(*matrixFix) matrixReq, c ...check) matrixRow {
		row := matrixRow{route: route, caller: caller, name: name, want: want, req: req}
		if len(c) > 0 {
			row.check = all(c...)
		}
		return row
	}
	own := spec()
	assigned := spec(assignedTo(callerJunior))
	foreignAssigned := spec(ownedBy(callerClient2), assignedTo(callerJunior2))
	ownTrashed := spec(inTrash)
	assignedTrashed := spec(assignedTo(callerJunior), inTrash)
	solved := spec(assignedTo(callerJunior), withStatus(ticketStatusSolved))
	approved := spec(assignedTo(callerJunior), withStatus(ticketStatusClientApproved))
	suspendedAssigned := spec(assignedTo(callerJunior), suspendedSpec)

	missingTicket := onMissingTicket("", nil)
	missingSuffix := func(s string) func(*matrixFix) matrixReq { return onMissingTicket(s, nil) }
	missingAttachment := fixed("/api/attachments/" + uuid.NewString() + "/file")
	missingHandover := func(*matrixFix) matrixReq {
		return matrixReq{path: "/api/handovers/" + uuid.NewString() + "/respond", body: map[string]any{"status": handoverStatusRejected}}
	}

	comment := func(*matrixFix) any { return map[string]any{"content": "hello"} }
	upload := func(spec func(*matrixFix) ticketSpec) func(*matrixFix) matrixReq {
		return func(f *matrixFix) matrixReq {
			id := f.tk(spec(f))
			f.ids["ticket"] = id
			raw, ct := multipartPNG("photo.png")
			return matrixReq{path: "/api/tickets/" + id.String() + "/attachments", raw: raw, contentType: ct}
		}
	}
	missingUpload := func(*matrixFix) matrixReq {
		raw, ct := multipartPNG("photo.png")
		return matrixReq{path: "/api/tickets/" + uuid.NewString() + "/attachments", raw: raw, contentType: ct}
	}
	// noRows asserts table holds no row for f.ids["ticket"] (rejected writes).
	noRows := func(table string) check {
		return func(t *testing.T, f *matrixFix, _ matrixRes) {
			t.Helper()
			var n int
			if err := f.e.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE ticket_id = $1`, f.ids["ticket"]).Scan(&n); err != nil {
				t.Fatalf("count %s: %v", table, err)
			}
			if n != 0 {
				t.Fatalf("rejected request stored %d rows in %s", n, table)
			}
		}
	}
	// gone asserts the row f.ids[key] no longer exists in table.
	gone := func(table, key string) check {
		return func(t *testing.T, f *matrixFix, _ matrixRes) {
			t.Helper()
			var n int
			if err := f.e.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE id = $1`, f.ids[key]).Scan(&n); err != nil {
				t.Fatalf("count %s: %v", table, err)
			}
			if n != 0 {
				t.Fatalf("%s row %s still exists after delete", table, f.ids[key])
			}
		}
	}
	forceTo := func(key string) func(*matrixFix) any {
		return func(f *matrixFix) any { return map[string]any{"assigned_to": f.id(key)} }
	}
	handoverTo := func(key string) func(*matrixFix) any {
		return func(f *matrixFix) any { return map[string]any{"to_user": f.id(key)} }
	}
	newTicket := map[string]any{"title": "matrix", "description": "matrix", "category": "Hardware"}

	// List fixtures: tickets in several relations to the caller, kept in f.ids.
	listFixture := func(path string) func(*matrixFix) matrixReq {
		return func(f *matrixFix) matrixReq {
			f.ids["own"] = f.tk(f.own())
			f.ids["ownAssigned"] = f.tk(f.assigned())
			f.ids["foreign"] = f.tk(ticketSpec{owner: f.id(callerClient2)})
			f.ids["foreignAssigned"] = f.tk(ticketSpec{owner: f.id(callerClient2), assignee: f.id(callerJunior2)})
			f.ids["foreignAssignedJunior"] = f.tk(ticketSpec{owner: f.id(callerClient2), assignee: f.id(callerJunior)})
			f.ids["ownTrashed"] = f.tk(ticketSpec{owner: f.id(callerOwner), trashed: true})
			f.ids["foreignTrashed"] = f.tk(ticketSpec{owner: f.id(callerClient2), trashed: true})
			f.ids["foreignTrashedAssignedJunior"] = f.tk(ticketSpec{owner: f.id(callerClient2), assignee: f.id(callerJunior), trashed: true})
			return matrixReq{path: path}
		}
	}
	// listQuery is listFixture with a query string built from the fixture.
	listQuery := func(base string, q func(*matrixFix) string) func(*matrixFix) matrixReq {
		return func(f *matrixFix) matrixReq {
			req := listFixture(base)(f)
			req.path = base + "?" + q(f)
			return req
		}
	}
	foreignTitle := func(f *matrixFix) string {
		return "q=" + strings.ReplaceAll(f.e.load(f.ids["foreign"]).Title, " ", "+")
	}

	// Role-change fixture: a throwaway user whose role the admin row changes.
	otherUser := func(path string, body any) func(*matrixFix) matrixReq {
		return func(f *matrixFix) matrixReq {
			u := f.e.user("client")
			f.ids["user"] = u.ID
			return matrixReq{path: strings.Replace(path, "{id}", u.ID.String(), 1), body: body}
		}
	}
	selfRole := func(caller, role string) func(*matrixFix) matrixReq {
		return func(f *matrixFix) matrixReq {
			return matrixReq{path: "/api/users/" + f.id(caller).String() + "/role", body: map[string]any{"role": role}}
		}
	}
	roleIs := func(want string) check {
		return func(t *testing.T, f *matrixFix, _ matrixRes) {
			if got := f.e.mustUser(f.ids["user"]).Role; got != want {
				t.Fatalf("role = %q, want %q", got, want)
			}
		}
	}

	pendingFor := func() func(*matrixFix) matrixReq {
		return func(f *matrixFix) matrixReq {
			a := f.tk(f.assigned())
			b := f.tk(f.assigned())
			f.ids["toJunior2"] = f.e.handover(a, f.id(callerJunior), f.id(callerJunior2)).ID
			f.ids["toMid"] = f.e.handover(b, f.id(callerJunior), f.id(callerMid)).ID
			return matrixReq{path: "/api/handovers/pending"}
		}
	}

	rows := []matrixRow{
		// Infrastructure. Restricting /metrics and /debug/pprof exposure is
		// not done yet; the rows pin current behaviour.
		r("GET /metrics", callerAnon, "public (current behaviour)", http.StatusOK, fixed("/metrics")),
		r("GET /debug/pprof/", callerAnon, "", http.StatusUnauthorized, fixed("/debug/pprof/")),
		r("GET /debug/pprof/", callerMid, "", http.StatusForbidden, fixed("/debug/pprof/")),
		r("GET /debug/pprof/", callerSenior, "", http.StatusOK, fixed("/debug/pprof/")),
		r("GET /debug/pprof/profile", callerAnon, "", http.StatusUnauthorized, fixed("/debug/pprof/profile?seconds=1")),
		r("GET /debug/pprof/profile", callerMid, "", http.StatusForbidden, fixed("/debug/pprof/profile?seconds=1")),
		r("GET /debug/pprof/profile", callerSenior, "", http.StatusOK, fixed("/debug/pprof/profile?seconds=1")),
		r("GET /api/livez", callerAnon, "public", http.StatusOK, fixed("/api/livez")),
		r("GET /api/healthz", callerAnon, "public", http.StatusOK, fixed("/api/healthz")),
		r("GET /api/password-policy", callerAnon, "public", http.StatusOK, fixed("/api/password-policy")),

		// Users.
		r("POST /api/users", callerAnon, "", http.StatusUnauthorized, withBody("/api/users", map[string]any{})),
		r("POST /api/users", callerSenior, "senior cannot create an admin", http.StatusForbidden,
			withBody("/api/users", map[string]any{"email": "x@matrix.test", "password": "Secretpassword123!", "role": "admin"})),
		r("POST /api/users", callerAdmin, "admin creates", http.StatusCreated,
			withBody("/api/users", map[string]any{"email": "new@matrix.test", "password": "Secretpassword123!", "role": "junior"}), onlyUserFields),
		r("POST /api/users", callerAdmin, "extra field requires_password_change rejected", http.StatusBadRequest,
			withBody("/api/users", map[string]any{"email": "extra@matrix.test", "password": "Secretpassword123!", "role": "junior", "requires_password_change": false})),
		r("GET /api/users", callerAnon, "", http.StatusUnauthorized, fixed("/api/users")),
		r("GET /api/users", callerOwner, "self only, no secrets", http.StatusOK, fixed("/api/users"), onlyUserFields,
			func(t *testing.T, f *matrixFix, res matrixRes) {
				if ids := idsOf(t, res.body, "id"); len(ids) != 1 || ids[0] != f.id(callerOwner).String() {
					t.Fatalf("GET /api/users returned %v, want only the caller", ids)
				}
			}),
		r("GET /api/users/list", callerAnon, "", http.StatusUnauthorized, fixed("/api/users/list")),
		r("GET /api/users/list", callerOwner, "", http.StatusForbidden, fixed("/api/users/list")),
		r("GET /api/users/list", callerJunior, "no secrets", http.StatusOK, fixed("/api/users/list"), onlyUserFields),
		r("PUT /api/users/{id}/role", callerAnon, "", http.StatusUnauthorized, otherUser("/api/users/{id}/role", map[string]any{"role": "admin"}), roleIs("client")),
		r("PUT /api/users/{id}/role", callerOwner, "client raises own role", http.StatusForbidden, selfRole(callerOwner, "admin")),
		r("PUT /api/users/{id}/role", callerJunior, "junior raises own role", http.StatusForbidden, selfRole(callerJunior, "admin")),
		r("PUT /api/users/{id}/role", callerSenior, "senior raises own role", http.StatusForbidden, selfRole(callerSenior, "admin")),
		r("PUT /api/users/{id}/role", callerSenior, "senior changes another user", http.StatusForbidden, otherUser("/api/users/{id}/role", map[string]any{"role": "senior"}), roleIs("client")),
		r("PUT /api/users/{id}/role", callerAdmin, "admin changes own role", http.StatusForbidden, selfRole(callerAdmin, "client")),
		r("PUT /api/users/{id}/role", callerAdmin, "admin changes another user", http.StatusOK, otherUser("/api/users/{id}/role", map[string]any{"role": "junior"}), roleIs("junior")),
		r("PUT /api/users/{id}/role", callerAdmin, "missing user", http.StatusNotFound, withBody("/api/users/"+uuid.NewString()+"/role", map[string]any{"role": "junior"})),
		r("POST /api/users/change-password", callerAnon, "wrong password", http.StatusUnauthorized,
			withBody("/api/users/change-password", map[string]any{"email": "nobody@matrix.test", "old_password": "x", "new_password": "Secretpassword123!"})),
		r("POST /api/users/change-password", callerAnon, "extra field role rejected", http.StatusBadRequest,
			func(f *matrixFix) matrixReq {
				return matrixReq{path: "/api/users/change-password", body: map[string]any{
					"email": f.u(callerOwner).Email, "old_password": "x", "new_password": "Secretpassword123!", "role": "admin",
				}}
			}),
		r("POST /api/users/forgot-password", callerAnon, "always 200, no token", http.StatusOK,
			withBody("/api/users/forgot-password", map[string]any{"email": "nobody@matrix.test"}),
			func(t *testing.T, _ *matrixFix, res matrixRes) {
				if strings.Contains(strings.ToLower(string(res.body)), "token") {
					t.Fatalf("forgot-password body mentions a token: %s", res.body)
				}
			}),
		r("POST /api/users/reset-password", callerAnon, "unknown token", http.StatusBadRequest,
			withBody("/api/users/reset-password", map[string]any{"token": "bogus", "new_password": "Secretpassword123!"})),
		r("POST /api/login", callerAnon, "bad credentials", http.StatusUnauthorized,
			withBody("/api/login", map[string]any{"email": "nobody@matrix.test", "password": "x"})),
		r("POST /api/refresh", callerAnon, "no token", http.StatusBadRequest, fixed("/api/refresh")),
		r("POST /api/revoke", callerAnon, "no token", http.StatusBadRequest, fixed("/api/revoke")),

		// Ticket create and lists.
		r("POST /api/tickets", callerAnon, "", http.StatusUnauthorized, withBody("/api/tickets", newTicket)),
		r("POST /api/tickets", callerOwner, "creates as caller", http.StatusCreated, withBody("/api/tickets", newTicket),
			func(t *testing.T, f *matrixFix, res matrixRes) {
				if got := idsOf(t, res.body, "user_id"); len(got) != 1 || got[0] != f.id(callerOwner).String() {
					t.Fatalf("created ticket user_id = %v", got)
				}
			}),
		r("POST /api/tickets", callerOwner, "mass assignment rejected", http.StatusBadRequest,
			func(f *matrixFix) matrixReq {
				return countTickets("/api/tickets", map[string]any{
					"title": "matrix", "description": "matrix", "category": "Hardware",
					"user_id": f.id(callerClient2), "assigned_to": f.id(callerJunior), "status": ticketStatusClosed,
					"sla_deadline": "2000-01-01T00:00:00Z", "deleted_at": "2000-01-01T00:00:00Z", "role": "admin",
				})(f)
			}, noNewTicket),
		r("GET /api/tickets", callerAnon, "", http.StatusUnauthorized, fixed("/api/tickets")),
		r("GET /api/tickets", callerOwner, "client sees own only", http.StatusOK, listFixture("/api/tickets?limit=100"),
			listScope([]string{"own", "ownAssigned"}, []string{"foreign", "foreignAssigned", "foreignAssignedJunior", "ownTrashed", "foreignTrashed"})),
		r("GET /api/tickets", callerOwner, "client user_id filter", http.StatusForbidden,
			listQuery("/api/tickets", func(f *matrixFix) string { return "user_id=" + f.id(callerClient2).String() })),
		r("GET /api/tickets", callerOwner, "client assigned=<id> filter", http.StatusForbidden,
			listQuery("/api/tickets", func(f *matrixFix) string { return "assigned=" + f.id(callerJunior2).String() })),
		r("GET /api/tickets", callerOwner, "client assigned=none inbox", http.StatusBadRequest,
			listQuery("/api/tickets", func(*matrixFix) string { return "assigned=none" })),
		r("GET /api/tickets", callerOwner, "client q cannot widen scope", http.StatusOK,
			listQuery("/api/tickets", foreignTitle), listScope(nil, []string{"foreign"})),
		r("GET /api/tickets", callerJunior, "junior list: own, assigned, unassigned Open", http.StatusOK, listFixture("/api/tickets?limit=100"),
			listScope([]string{"ownAssigned", "foreignAssignedJunior", "own"}, []string{"foreignAssigned", "ownTrashed", "foreignTrashed", "foreignTrashedAssignedJunior"})),
		r("GET /api/tickets", callerJunior, "junior user_id filter", http.StatusForbidden,
			listQuery("/api/tickets", func(f *matrixFix) string { return "user_id=" + f.id(callerClient2).String() })),
		r("GET /api/tickets", callerJunior, "junior assigned=<other> filter", http.StatusForbidden,
			listQuery("/api/tickets", func(f *matrixFix) string { return "assigned=" + f.id(callerJunior2).String() })),
		r("GET /api/tickets", callerSenior, "senior sees all live", http.StatusOK, listFixture("/api/tickets?limit=100&sort=newest"),
			listScope([]string{"own", "foreign", "foreignAssigned"}, []string{"ownTrashed", "foreignTrashed"})),
		// mid uses the technician scope (own, assigned to it, unassigned
		// Open); admin uses the all-live-tickets scope.
		r("GET /api/tickets", callerMid, "mid list: technician scope", http.StatusOK, listFixture("/api/tickets?limit=100"),
			listScope([]string{"own", "foreign"}, []string{"ownAssigned", "foreignAssigned", "foreignAssignedJunior", "ownTrashed", "foreignTrashed", "foreignTrashedAssignedJunior"})),
		r("GET /api/tickets", callerMid, "mid assigned=<other> filter", http.StatusForbidden,
			listQuery("/api/tickets", func(f *matrixFix) string { return "assigned=" + f.id(callerJunior).String() })),
		r("GET /api/tickets", callerAdmin, "admin sees all live", http.StatusOK, listFixture("/api/tickets?limit=100"),
			listScope([]string{"own", "ownAssigned", "foreign", "foreignAssigned", "foreignAssignedJunior"}, []string{"ownTrashed", "foreignTrashed", "foreignTrashedAssignedJunior"})),
		r("GET /api/trash", callerAnon, "", http.StatusUnauthorized, fixed("/api/trash")),
		r("GET /api/trash", callerOwner, "client sees own trash only", http.StatusOK, listFixture("/api/trash?limit=100"),
			listScope([]string{"ownTrashed"}, []string{"foreignTrashed", "foreignTrashedAssignedJunior", "own"})),
		r("GET /api/trash", callerJunior, "junior does not see trashed ticket assigned to it", http.StatusOK, listFixture("/api/trash?limit=100"),
			listScope(nil, []string{"ownTrashed", "foreignTrashed", "foreignTrashedAssignedJunior"})),
		r("GET /api/trash", callerOwner, "client user_id filter", http.StatusForbidden,
			listQuery("/api/trash", func(f *matrixFix) string { return "user_id=" + f.id(callerClient2).String() })),
		r("GET /api/trash", callerSenior, "senior sees all trash", http.StatusOK, listFixture("/api/trash?limit=100"),
			listScope([]string{"ownTrashed", "foreignTrashed"}, []string{"own"})),
		r("GET /api/trash", callerMid, "mid sees only its own trash (none)", http.StatusOK, listFixture("/api/trash?limit=100"),
			listScope(nil, []string{"ownTrashed", "foreignTrashed", "foreignTrashedAssignedJunior", "own"})),
		r("GET /api/trash", callerAdmin, "admin sees all trash", http.StatusOK, listFixture("/api/trash?limit=100"),
			listScope([]string{"ownTrashed", "foreignTrashed", "foreignTrashedAssignedJunior"}, []string{"own", "foreignAssigned"})),

		// Ticket read.
		r("GET /api/tickets/{id}", callerAnon, "", http.StatusUnauthorized, onTicket(own, "", nil)),
		r("GET /api/tickets/{id}", callerOwner, "own", http.StatusOK, onTicket(own, "", nil)),
		r("GET /api/tickets/{id}", callerOwner, "own trashed", http.StatusOK, onTicket(ownTrashed, "", nil)),
		r("GET /api/tickets/{id}", callerOwner, "missing", http.StatusNotFound, missingTicket),
		r("GET /api/tickets/{id}", callerClient2, "foreign is indistinguishable from missing", http.StatusNotFound, onTicket(own, "", nil), sameAs(missingTicket)),
		r("GET /api/tickets/{id}", callerJunior2, "staff reads any live ticket", http.StatusOK, onTicket(assigned, "", nil)),
		r("GET /api/tickets/{id}", callerJunior, "assignee of a trashed foreign ticket", http.StatusNotFound, onTicket(assignedTrashed, "", nil), sameAs(missingTicket)),
		r("POST /api/tickets/suggest-category", callerAnon, "", http.StatusUnauthorized, withBody("/api/tickets/suggest-category", map[string]any{"title": "a", "description": "b"})),
		r("POST /api/tickets/suggest-category", callerOwner, "", http.StatusOK, withBody("/api/tickets/suggest-category", map[string]any{"title": "a", "description": "b"})),

		// Thread reads: comments, attachments, audit log.
		r("GET /api/tickets/{id}/comments", callerAnon, "", http.StatusUnauthorized, onTicket(own, "/comments", nil)),
		r("GET /api/tickets/{id}/comments", callerOwner, "own", http.StatusOK, onTicket(own, "/comments", nil)),
		r("GET /api/tickets/{id}/comments", callerClient2, "foreign is indistinguishable from missing", http.StatusNotFound, onTicket(own, "/comments", nil), sameAs(missingSuffix("/comments"))),
		r("GET /api/tickets/{id}/comments", callerJunior2, "staff reads any live ticket", http.StatusOK, onTicket(assigned, "/comments", nil)),
		r("GET /api/tickets/{id}/comments", callerJunior, "trashed foreign", http.StatusNotFound, onTicket(assignedTrashed, "/comments", nil), sameAs(missingSuffix("/comments"))),
		r("GET /api/tickets/{id}/attachments", callerAnon, "", http.StatusUnauthorized, onTicket(own, "/attachments", nil)),
		r("GET /api/tickets/{id}/attachments", callerOwner, "own", http.StatusOK, onTicket(own, "/attachments", nil)),
		r("GET /api/tickets/{id}/attachments", callerClient2, "foreign is indistinguishable from missing", http.StatusNotFound, onTicket(own, "/attachments", nil), sameAs(missingSuffix("/attachments"))),
		r("GET /api/tickets/{id}/attachments", callerMid, "staff reads any live ticket", http.StatusOK, onTicket(assigned, "/attachments", nil)),
		r("GET /api/tickets/{id}/logs", callerAnon, "", http.StatusUnauthorized, onTicket(own, "/logs", nil)),
		r("GET /api/tickets/{id}/logs", callerOwner, "own", http.StatusOK, onTicket(own, "/logs", nil)),
		r("GET /api/tickets/{id}/logs", callerClient2, "foreign is indistinguishable from missing", http.StatusNotFound, onTicket(own, "/logs", nil), sameAs(missingSuffix("/logs"))),
		r("GET /api/tickets/{id}/logs", callerJunior2, "staff reads any live ticket", http.StatusOK, onTicket(assigned, "/logs", nil)),
		r("GET /api/attachments/{id}/file", callerAnon, "", http.StatusUnauthorized, onAttachment(own)),
		r("GET /api/attachments/{id}/file", callerOwner, "own", http.StatusOK, onAttachment(own),
			func(t *testing.T, _ *matrixFix, res matrixRes) {
				if got := res.header.Get("X-Content-Type-Options"); got != "nosniff" {
					t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
				}
			}),
		r("GET /api/attachments/{id}/file", callerOwner, "missing", http.StatusNotFound, missingAttachment),
		r("GET /api/attachments/{id}/file", callerClient2, "foreign is indistinguishable from missing attachment", http.StatusNotFound, onAttachment(own), sameAs(missingAttachment)),
		r("GET /api/attachments/{id}/file", callerJunior, "trashed foreign is indistinguishable from missing attachment", http.StatusNotFound, onAttachment(assignedTrashed), sameAs(missingAttachment)),
		r("GET /api/attachments/{id}/file", callerJunior2, "staff reads any live ticket", http.StatusOK, onAttachment(assigned)),

		// Thread writes.
		r("POST /api/tickets/{id}/comments", callerAnon, "", http.StatusUnauthorized, onTicket(own, "/comments", comment)),
		r("POST /api/tickets/{id}/comments", callerOwner, "own", http.StatusCreated, onTicket(own, "/comments", comment),
			func(t *testing.T, f *matrixFix, res matrixRes) {
				if got := idsOf(t, res.body, "user_id"); len(got) != 1 || got[0] != f.id(callerOwner).String() {
					t.Fatalf("comment user_id = %v", got)
				}
			}),
		r("POST /api/tickets/{id}/comments", callerOwner, "mass assignment user_id rejected", http.StatusBadRequest,
			onTicket(own, "/comments", func(f *matrixFix) any {
				return map[string]any{"content": "x", "user_id": f.id(callerClient2), "ticket_id": uuid.New()}
			}),
			noRows("ticket_comments")),
		r("POST /api/tickets/{id}/comments", callerClient2, "foreign is indistinguishable from missing", http.StatusNotFound,
			onTicket(own, "/comments", comment), noRows("ticket_comments"), sameAs(onMissingTicket("/comments", comment))),
		r("POST /api/tickets/{id}/comments", callerJunior2, "visible but not workable", http.StatusForbidden, onTicket(own, "/comments", comment)),
		r("POST /api/tickets/{id}/comments", callerMid, "visible but not workable", http.StatusForbidden, onTicket(assigned, "/comments", comment)),
		r("POST /api/tickets/{id}/comments", callerJunior, "assignee", http.StatusCreated, onTicket(assigned, "/comments", comment)),
		r("POST /api/tickets/{id}/comments", callerOwner, "own trashed", http.StatusConflict, onTicket(ownTrashed, "/comments", comment)),
		r("POST /api/tickets/{id}/attachments", callerAnon, "", http.StatusUnauthorized, upload(own)),
		r("POST /api/tickets/{id}/attachments", callerOwner, "own", http.StatusCreated, upload(own)),
		r("POST /api/tickets/{id}/attachments", callerClient2, "foreign is indistinguishable from missing", http.StatusNotFound,
			upload(own), noRows("ticket_attachments"), sameAs(missingUpload)),
		r("POST /api/tickets/{id}/attachments", callerMid, "visible but not workable", http.StatusForbidden, upload(own)),

		// Lifecycle (finer ordering lives in TestLifecycleAuthorizationOrderPG).
		r("PUT /api/tickets/{id}/assign", callerAnon, "", http.StatusUnauthorized, onTicket(own, "/assign", nil)),
		r("PUT /api/tickets/{id}/assign", callerOwner, "client", http.StatusForbidden, onTicket(own, "/assign", nil), ticketUnchanged(own)),
		r("PUT /api/tickets/{id}/assign", callerJunior, "unassigned", http.StatusOK, onTicket(own, "/assign", nil)),
		r("PUT /api/tickets/{id}/assign", callerJunior2, "assigned to another", http.StatusForbidden, onTicket(assigned, "/assign", nil), ticketUnchanged(assigned)),
		r("PUT /api/tickets/{id}/unassign", callerAnon, "", http.StatusUnauthorized, onTicket(assigned, "/unassign", nil)),
		r("PUT /api/tickets/{id}/unassign", callerOwner, "client", http.StatusForbidden, onTicket(assigned, "/unassign", nil)),
		r("PUT /api/tickets/{id}/unassign", callerJunior2, "not the assignee", http.StatusForbidden, onTicket(assigned, "/unassign", nil), ticketUnchanged(assigned)),
		r("PUT /api/tickets/{id}/unassign", callerJunior, "assignee", http.StatusOK, onTicket(assigned, "/unassign", nil)),
		r("PUT /api/tickets/{id}/suspend", callerAnon, "", http.StatusUnauthorized, onTicket(assigned, "/suspend", nil)),
		r("PUT /api/tickets/{id}/suspend", callerOwner, "client", http.StatusForbidden, onTicket(assigned, "/suspend", nil)),
		r("PUT /api/tickets/{id}/suspend", callerJunior2, "not the assignee", http.StatusForbidden, onTicket(assigned, "/suspend", nil)),
		r("PUT /api/tickets/{id}/suspend", callerJunior, "assignee", http.StatusOK, onTicket(assigned, "/suspend", nil)),
		r("PUT /api/tickets/{id}/resume", callerAnon, "", http.StatusUnauthorized, onTicket(suspendedAssigned, "/resume", nil)),
		r("PUT /api/tickets/{id}/resume", callerOwner, "client", http.StatusForbidden, onTicket(suspendedAssigned, "/resume", nil)),
		r("PUT /api/tickets/{id}/resume", callerJunior2, "not the assignee", http.StatusForbidden, onTicket(suspendedAssigned, "/resume", nil)),
		r("PUT /api/tickets/{id}/resume", callerJunior, "assignee", http.StatusOK, onTicket(suspendedAssigned, "/resume", nil)),
		r("PUT /api/tickets/{id}/force_assign", callerAnon, "", http.StatusUnauthorized, onTicket(own, "/force_assign", forceTo(callerJunior2))),
		r("PUT /api/tickets/{id}/force_assign", callerMid, "", http.StatusForbidden, onTicket(own, "/force_assign", forceTo(callerJunior2)), ticketUnchanged(own)),
		r("PUT /api/tickets/{id}/force_assign", callerSenior, "", http.StatusOK, onTicket(own, "/force_assign", forceTo(callerJunior2))),
		r("PUT /api/tickets/{id}/force_assign", callerSenior, "client as assignee", http.StatusBadRequest, onTicket(own, "/force_assign", forceTo(callerClient2)), ticketUnchanged(own)),
		r("PUT /api/tickets/{id}/resolve", callerAnon, "", http.StatusUnauthorized, onTicket(assigned, "/resolve", nil)),
		r("PUT /api/tickets/{id}/resolve", callerOwner, "client", http.StatusForbidden, onTicket(assigned, "/resolve", nil)),
		r("PUT /api/tickets/{id}/resolve", callerJunior2, "not the assignee", http.StatusForbidden, onTicket(assigned, "/resolve", nil), ticketUnchanged(assigned)),
		r("PUT /api/tickets/{id}/resolve", callerJunior, "assignee", http.StatusOK, onTicket(assigned, "/resolve", nil)),
		r("PUT /api/tickets/{id}/client_approve", callerAnon, "", http.StatusUnauthorized, onTicket(solved, "/client_approve", nil)),
		r("PUT /api/tickets/{id}/client_approve", callerClient2, "foreign", http.StatusNotFound, onTicket(solved, "/client_approve", nil), ticketUnchanged(solved)),
		r("PUT /api/tickets/{id}/client_approve", callerJunior, "staff non-owner", http.StatusForbidden, onTicket(solved, "/client_approve", nil)),
		r("PUT /api/tickets/{id}/client_approve", callerOwner, "owner", http.StatusOK, onTicket(solved, "/client_approve", nil)),
		r("PUT /api/tickets/{id}/close", callerAnon, "", http.StatusUnauthorized, onTicket(approved, "/close", nil)),
		r("PUT /api/tickets/{id}/close", callerMid, "", http.StatusForbidden, onTicket(approved, "/close", nil), ticketUnchanged(approved)),
		r("PUT /api/tickets/{id}/close", callerSenior, "", http.StatusOK, onTicket(approved, "/close", nil)),
		r("POST /api/tickets/{id}/handover", callerAnon, "", http.StatusUnauthorized, onTicket(assigned, "/handover", handoverTo(callerJunior2))),
		r("POST /api/tickets/{id}/handover", callerOwner, "client", http.StatusForbidden, onTicket(assigned, "/handover", handoverTo(callerJunior2))),
		r("POST /api/tickets/{id}/handover", callerJunior2, "not the assignee", http.StatusForbidden, onTicket(assigned, "/handover", handoverTo(callerMid))),
		r("POST /api/tickets/{id}/handover", callerJunior, "assignee", http.StatusCreated, onTicket(assigned, "/handover", handoverTo(callerJunior2))),

		// Trash.
		r("DELETE /api/tickets/{id}", callerAnon, "", http.StatusUnauthorized, onTicket(own, "", nil)),
		r("DELETE /api/tickets/{id}", callerClient2, "foreign", http.StatusNotFound, onTicket(own, "", nil), ticketUnchanged(own)),
		r("DELETE /api/tickets/{id}", callerJunior, "assigned without ownership", http.StatusForbidden, onTicket(assigned, "", nil), ticketUnchanged(assigned)),
		r("DELETE /api/tickets/{id}", callerOwner, "owner", http.StatusNoContent, onTicket(own, "", nil)),
		r("PUT /api/tickets/{id}/trash", callerAnon, "", http.StatusUnauthorized, onTicket(own, "/trash", nil)),
		r("PUT /api/tickets/{id}/trash", callerClient2, "foreign", http.StatusNotFound, onTicket(own, "/trash", nil), ticketUnchanged(own)),
		r("PUT /api/tickets/{id}/trash", callerJunior, "assigned without ownership", http.StatusForbidden, onTicket(assigned, "/trash", nil), ticketUnchanged(assigned)),
		r("PUT /api/tickets/{id}/trash", callerSenior, "senior", http.StatusNoContent, onTicket(foreignAssigned, "/trash", nil)),
		r("PUT /api/tickets/{id}/restore", callerAnon, "", http.StatusUnauthorized, onTicket(ownTrashed, "/restore", nil)),
		r("PUT /api/tickets/{id}/restore", callerClient2, "foreign", http.StatusNotFound, onTicket(ownTrashed, "/restore", nil), ticketUnchanged(ownTrashed)),
		r("PUT /api/tickets/{id}/restore", callerJunior, "assignee of trashed foreign", http.StatusNotFound, onTicket(assignedTrashed, "/restore", nil), ticketUnchanged(assignedTrashed)),
		r("PUT /api/tickets/{id}/restore", callerOwner, "owner", http.StatusOK, onTicket(ownTrashed, "/restore", nil)),
		r("DELETE /api/tickets/{id}/permanent", callerAnon, "", http.StatusUnauthorized, onTicket(ownTrashed, "/permanent", nil)),
		r("DELETE /api/tickets/{id}/permanent", callerClient2, "foreign", http.StatusNotFound, onTicket(ownTrashed, "/permanent", nil), ticketUnchanged(ownTrashed)),
		r("DELETE /api/tickets/{id}/permanent", callerOwner, "owner", http.StatusNoContent, onTicket(ownTrashed, "/permanent", nil)),
		r("PUT /api/tickets/{id}/permanent", callerAnon, "", http.StatusUnauthorized, onTicket(ownTrashed, "/permanent", nil)),
		r("PUT /api/tickets/{id}/permanent", callerJunior, "assignee of trashed foreign", http.StatusNotFound, onTicket(assignedTrashed, "/permanent", nil), ticketUnchanged(assignedTrashed)),
		r("PUT /api/tickets/{id}/permanent", callerSenior, "senior", http.StatusNoContent, onTicket(ownTrashed, "/permanent", nil)),

		// Settings, SLA, analytics.
		r("GET /api/settings", callerAnon, "", http.StatusUnauthorized, fixed("/api/settings")),
		r("GET /api/settings", callerMid, "", http.StatusForbidden, fixed("/api/settings")),
		r("GET /api/settings", callerSenior, "", http.StatusOK, fixed("/api/settings")),
		r("PUT /api/settings/{key}", callerAnon, "", http.StatusUnauthorized, withBody("/api/settings/MAX_UPLOAD_SIZE_BYTES", map[string]any{"value": "5242880"})),
		r("PUT /api/settings/{key}", callerMid, "", http.StatusForbidden, withBody("/api/settings/MAX_UPLOAD_SIZE_BYTES", map[string]any{"value": "1"})),
		r("PUT /api/settings/{key}", callerSenior, "", http.StatusOK, withBody("/api/settings/MAX_UPLOAD_SIZE_BYTES", map[string]any{"value": "5242880"})),
		r("GET /api/sla", callerAnon, "", http.StatusUnauthorized, fixed("/api/sla")),
		r("GET /api/sla", callerMid, "", http.StatusForbidden, fixed("/api/sla")),
		r("GET /api/sla", callerSenior, "", http.StatusOK, fixed("/api/sla")),
		r("PUT /api/sla/{priority}", callerAnon, "", http.StatusUnauthorized, withBody("/api/sla/Low", map[string]any{"deadline_hours": 1})),
		r("PUT /api/sla/{priority}", callerMid, "", http.StatusForbidden, withBody("/api/sla/Low", map[string]any{"deadline_hours": 1})),
		r("PUT /api/sla/{priority}", callerSenior, "", http.StatusOK, func(f *matrixFix) matrixReq {
			hours, err := f.e.q.GetSLAHours(f.e.t.Context(), ticketPriorityLow)
			if err != nil {
				f.e.t.Fatalf("sla hours: %v", err)
			}
			return matrixReq{path: "/api/sla/Low", body: map[string]any{"deadline_hours": hours}}
		}),
		r("GET /api/analytics/overview", callerAnon, "", http.StatusUnauthorized, fixed("/api/analytics/overview")),
		r("GET /api/analytics/overview", callerMid, "", http.StatusForbidden, fixed("/api/analytics/overview")),
		r("GET /api/analytics/overview", callerSenior, "", http.StatusOK, fixed("/api/analytics/overview")),
		r("GET /api/analytics/technician/{id}", callerAnon, "", http.StatusUnauthorized, func(f *matrixFix) matrixReq {
			return matrixReq{path: "/api/analytics/technician/" + f.id(callerJunior).String()}
		}),
		r("GET /api/analytics/technician/{id}", callerJunior, "self", http.StatusOK, func(f *matrixFix) matrixReq {
			return matrixReq{path: "/api/analytics/technician/" + f.id(callerJunior).String()}
		}),
		r("GET /api/analytics/technician/{id}", callerJunior, "another technician", http.StatusForbidden, func(f *matrixFix) matrixReq {
			return matrixReq{path: "/api/analytics/technician/" + f.id(callerJunior2).String()}
		}),
		r("GET /api/analytics/technician/{id}", callerOwner, "client another technician", http.StatusForbidden, func(f *matrixFix) matrixReq {
			return matrixReq{path: "/api/analytics/technician/" + f.id(callerJunior).String()}
		}),
		r("GET /api/analytics/technician/{id}", callerSenior, "senior any technician", http.StatusOK, func(f *matrixFix) matrixReq {
			return matrixReq{path: "/api/analytics/technician/" + f.id(callerJunior).String()}
		}),
		r("GET /api/analytics/technician/{id}", callerTech, "self: body counts only own tickets", http.StatusOK, onTechAnalytics(callerTech), techAnalyticsOwn),
		r("GET /api/analytics/technician/{id}", callerTech0, "self with no tickets: all zero", http.StatusOK, onTechAnalytics(callerTech0), techAnalyticsEmpty),
		r("GET /api/analytics/technician/{id}", callerSenior, "senior gets the target's counts, not its own", http.StatusOK, onTechAnalytics(callerTech), techAnalyticsOwn),
		r("GET /api/analytics/technician/{id}", callerSenior, "senior views technician with no tickets", http.StatusOK, onTechAnalytics(callerTech0), techAnalyticsEmpty),

		// Routing rules (Software/PowerPoint, which no matrix ticket uses, so
		// ticket creates are not routed; the body must pass the catalog check).
		r("POST /api/routing-rules", callerAnon, "", http.StatusUnauthorized, withBody("/api/routing-rules", map[string]any{})),
		r("POST /api/routing-rules", callerMid, "", http.StatusForbidden, withBody("/api/routing-rules", map[string]any{})),
		r("POST /api/routing-rules", callerSenior, "", http.StatusCreated, func(f *matrixFix) matrixReq {
			return matrixReq{path: "/api/routing-rules", body: map[string]any{"category": "Software", "subcategory": "PowerPoint", "assigned_to": f.id(callerJunior2)}}
		}),
		r("GET /api/routing-rules", callerAnon, "", http.StatusUnauthorized, fixed("/api/routing-rules")),
		r("GET /api/routing-rules", callerOwner, "", http.StatusForbidden, fixed("/api/routing-rules")),
		r("GET /api/routing-rules", callerJunior, "", http.StatusOK, fixed("/api/routing-rules")),
		r("DELETE /api/routing-rules/{id}", callerAnon, "", http.StatusUnauthorized, fixed("/api/routing-rules/"+uuid.NewString())),
		r("DELETE /api/routing-rules/{id}", callerMid, "", http.StatusForbidden, fixed("/api/routing-rules/"+uuid.NewString())),
		r("DELETE /api/routing-rules/{id}", callerSenior, "missing", http.StatusNotFound, fixed("/api/routing-rules/"+uuid.NewString())),
		r("DELETE /api/routing-rules/{id}", callerSenior, "existing", http.StatusNoContent, func(f *matrixFix) matrixReq {
			rule, err := f.e.q.CreateRoutingRule(f.e.t.Context(), database.CreateRoutingRuleParams{
				ID: uuid.New(), Category: "Other", AssignedTo: f.id(callerJunior2),
				Subcategory: sql.NullString{String: "matrix-delete-" + uuid.NewString()[:8], Valid: true},
			})
			if err != nil {
				f.e.t.Fatalf("create routing rule: %v", err)
			}
			f.ids["rule"] = rule.ID
			return matrixReq{path: "/api/routing-rules/" + rule.ID.String()}
		}, gone("routing_rules", "rule")),

		// VIP routing: admin only, reads included.
		r("POST /api/vip-routing", callerAnon, "", http.StatusUnauthorized, withBody("/api/vip-routing", map[string]any{})),
		r("POST /api/vip-routing", callerSenior, "", http.StatusForbidden, withBody("/api/vip-routing", map[string]any{})),
		r("POST /api/vip-routing", callerAdmin, "", http.StatusCreated, func(f *matrixFix) matrixReq {
			vip := f.e.user("client")
			return matrixReq{path: "/api/vip-routing", body: map[string]any{"client_id": vip.ID, "technician_id": f.id(callerJunior2)}}
		}),
		r("GET /api/vip-routing", callerAnon, "", http.StatusUnauthorized, fixed("/api/vip-routing")),
		r("GET /api/vip-routing", callerSenior, "", http.StatusForbidden, fixed("/api/vip-routing")),
		r("GET /api/vip-routing", callerAdmin, "", http.StatusOK, fixed("/api/vip-routing")),
		r("DELETE /api/vip-routing/{id}", callerAnon, "", http.StatusUnauthorized, fixed("/api/vip-routing/"+uuid.NewString())),
		r("DELETE /api/vip-routing/{id}", callerSenior, "", http.StatusForbidden, fixed("/api/vip-routing/"+uuid.NewString())),
		r("DELETE /api/vip-routing/{id}", callerAdmin, "missing", http.StatusNotFound, fixed("/api/vip-routing/"+uuid.NewString())),
		r("DELETE /api/vip-routing/{id}", callerAdmin, "existing", http.StatusNoContent, func(f *matrixFix) matrixReq {
			vip, err := f.e.q.CreateVIPRouting(f.e.t.Context(), database.CreateVIPRoutingParams{
				ClientID: f.e.user("client").ID, TechnicianID: f.id(callerJunior2),
			})
			if err != nil {
				f.e.t.Fatalf("create vip routing: %v", err)
			}
			f.ids["vip"] = vip.ID
			return matrixReq{path: "/api/vip-routing/" + vip.ID.String()}
		}, gone("vip_routings", "vip")),

		// Role limits.
		r("GET /api/role-limits", callerAnon, "", http.StatusUnauthorized, fixed("/api/role-limits")),
		r("GET /api/role-limits", callerOwner, "", http.StatusForbidden, fixed("/api/role-limits")),
		r("GET /api/role-limits", callerJunior, "", http.StatusOK, fixed("/api/role-limits")),
		r("PUT /api/role-limits/{role}", callerAnon, "", http.StatusUnauthorized, withBody("/api/role-limits/junior", map[string]any{"limit": 1})),
		r("PUT /api/role-limits/{role}", callerSenior, "", http.StatusForbidden, withBody("/api/role-limits/junior", map[string]any{"limit": 1})),
		r("PUT /api/role-limits/{role}", callerAdmin, "", http.StatusOK, func(f *matrixFix) matrixReq {
			var limit int
			if err := f.e.db.QueryRow(`SELECT max_concurrent_tickets FROM role_settings WHERE role_name = 'junior'`).Scan(&limit); err != nil {
				f.e.t.Fatalf("load cap: %v", err)
			}
			return matrixReq{path: "/api/role-limits/junior", body: map[string]any{"limit": limit}}
		}),

		// Handovers.
		r("GET /api/handovers/pending", callerAnon, "", http.StatusUnauthorized, fixed("/api/handovers/pending")),
		r("GET /api/handovers/pending", callerJunior2, "only handovers addressed to caller", http.StatusOK, pendingFor(),
			listScope([]string{"toJunior2"}, []string{"toMid"})),
		r("GET /api/handovers/pending", callerOwner, "client sees none", http.StatusOK, pendingFor(),
			listScope(nil, []string{"toJunior2", "toMid"})),
		r("GET /api/handovers/all", callerAnon, "", http.StatusUnauthorized, fixed("/api/handovers/all")),
		r("GET /api/handovers/all", callerMid, "", http.StatusForbidden, fixed("/api/handovers/all")),
		r("GET /api/handovers/all", callerSenior, "", http.StatusOK, fixed("/api/handovers/all")),
		r("POST /api/handovers/{id}/respond", callerAnon, "", http.StatusUnauthorized, onHandover(callerJunior2, "", "/respond", map[string]any{"status": handoverStatusRejected})),
		r("POST /api/handovers/{id}/respond", callerJunior2, "missing", http.StatusNotFound, missingHandover),
		r("POST /api/handovers/{id}/respond", callerMid, "addressed to another user is indistinguishable from missing", http.StatusNotFound,
			onHandover(callerJunior2, "", "/respond", map[string]any{"status": handoverStatusAccepted}), sameAs(missingHandover),
			func(t *testing.T, f *matrixFix, _ matrixRes) {
				if got := f.e.handoverStatus(f.ids["handover"]); got != handoverStatusPending {
					t.Fatalf("handover status = %q, want Pending", got)
				}
			}),
		r("POST /api/handovers/{id}/respond", callerOwner, "client, addressed to another user", http.StatusNotFound,
			onHandover(callerJunior2, "", "/respond", map[string]any{"status": handoverStatusRejected}), sameAs(missingHandover)),
		r("POST /api/handovers/{id}/respond", callerJunior2, "addressed to caller, not pending", http.StatusConflict,
			onHandover(callerJunior2, handoverStatusRejected, "/respond", map[string]any{"status": handoverStatusAccepted})),
		r("POST /api/handovers/{id}/respond", callerJunior2, "addressed to caller, reject", http.StatusOK,
			onHandover(callerJunior2, "", "/respond", map[string]any{"status": handoverStatusRejected})),
		r("PUT /api/handovers/{id}/admin_resolve", callerAnon, "", http.StatusUnauthorized, onHandover(callerJunior2, "", "/admin_resolve", map[string]any{"action": "cancel"})),
		r("PUT /api/handovers/{id}/admin_resolve", callerMid, "", http.StatusForbidden, onHandover(callerJunior2, "", "/admin_resolve", map[string]any{"action": "cancel"})),
		r("PUT /api/handovers/{id}/admin_resolve", callerSenior, "", http.StatusOK, onHandover(callerJunior2, "", "/admin_resolve", map[string]any{"action": "cancel"})),
	}
	return rows
}
