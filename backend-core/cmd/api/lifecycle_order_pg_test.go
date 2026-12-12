package main

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

// TestLifecycleAuthorizationOrderPG pins the response order of every ticket
// lifecycle and trash endpoint against real Postgres and the real router:
// missing or invisible ticket -> 404, visible but not permitted -> 403,
// permitted but wrong state -> 409. A caller must not learn the state of a
// ticket it is not allowed to act on.
func TestLifecycleAuthorizationOrderPG(t *testing.T) {
	e := newPGEnv(t)
	owner := e.user("client")
	stranger := e.user("client")
	assignee := e.user("junior")
	otherJunior := e.user("junior")
	senior := e.user("senior")
	// legacyClientAssignee models data written before assignees were
	// validated as staff: a client that is the assignee of a ticket.
	legacyClientAssignee := e.user("client")

	open := func() ticketSpec { return ticketSpec{owner: owner.ID} }
	mine := func() ticketSpec { return ticketSpec{owner: owner.ID, assignee: assignee.ID} }
	with := func(s ticketSpec, f func(*ticketSpec)) ticketSpec { f(&s); return s }
	suspended := func(s *ticketSpec) { s.suspended = true }
	trashed := func(s *ticketSpec) { s.trashed = true }
	status := func(st string) func(*ticketSpec) { return func(s *ticketSpec) { s.status = st } }

	type row struct {
		name   string
		method string
		action string // path suffix after /api/tickets/{id}; "" = DELETE /api/tickets/{id}
		caller database.User
		ticket *ticketSpec // nil = ticket does not exist
		body   func(ticketID uuid.UUID) any
		want   int
	}
	spec := func(s ticketSpec) *ticketSpec { return &s }
	forceBody := func(uuid.UUID) any { return map[string]any{"assigned_to": otherJunior.ID} }
	handoverBody := func(uuid.UUID) any { return map[string]any{"to_user": otherJunior.ID} }

	rows := []row{
		// assign (claim)
		{"assign missing", "PUT", "/assign", assignee, nil, nil, http.StatusNotFound},
		{"assign trashed foreign ticket is invisible", "PUT", "/assign", otherJunior, spec(with(open(), trashed)), nil, http.StatusNotFound},
		{"assign already assigned stays 403", "PUT", "/assign", otherJunior, spec(mine()), nil, http.StatusForbidden},

		// suspend
		{"suspend missing", "PUT", "/suspend", assignee, nil, nil, http.StatusNotFound},
		{"suspend by non-assignee on suspended ticket is 403", "PUT", "/suspend", otherJunior, spec(with(mine(), suspended)), nil, http.StatusForbidden},
		{"suspend already suspended by assignee is 409", "PUT", "/suspend", assignee, spec(with(mine(), suspended)), nil, http.StatusConflict},
		{"suspend solved by assignee is 409", "PUT", "/suspend", assignee, spec(with(mine(), status(ticketStatusSolved))), nil, http.StatusConflict},

		// resume
		{"resume missing", "PUT", "/resume", assignee, nil, nil, http.StatusNotFound},
		{"resume by non-assignee is 403", "PUT", "/resume", otherJunior, spec(with(mine(), suspended)), nil, http.StatusForbidden},
		{"resume not suspended by assignee is 409", "PUT", "/resume", assignee, spec(mine()), nil, http.StatusConflict},

		// unassign
		{"unassign missing", "PUT", "/unassign", assignee, nil, nil, http.StatusNotFound},
		{"unassign by non-assignee junior on solved ticket is 403", "PUT", "/unassign", otherJunior, spec(with(mine(), status(ticketStatusSolved))), nil, http.StatusForbidden},
		{"unassign solved by assignee is 409", "PUT", "/unassign", assignee, spec(with(mine(), status(ticketStatusSolved))), nil, http.StatusConflict},
		{"unassign unassigned by senior is 409", "PUT", "/unassign", senior, spec(open()), nil, http.StatusConflict},

		// force-assign
		{"force-assign missing", "PUT", "/force_assign", senior, nil, forceBody, http.StatusNotFound},
		{"force-assign solved is 409", "PUT", "/force_assign", senior, spec(with(mine(), status(ticketStatusSolved))), forceBody, http.StatusConflict},
		{"force-assign by junior is 403", "PUT", "/force_assign", assignee, spec(open()), forceBody, http.StatusForbidden},

		// resolve
		{"resolve by client is 403 at the route", "PUT", "/resolve", owner, spec(mine()), nil, http.StatusForbidden},
		{"resolve by a client assignee is 403 at the route", "PUT", "/resolve", legacyClientAssignee, spec(ticketSpec{owner: owner.ID, assignee: legacyClientAssignee.ID}), nil, http.StatusForbidden},
		{"resolve missing", "PUT", "/resolve", assignee, nil, nil, http.StatusNotFound},
		{"resolve suspended by non-assignee is 403", "PUT", "/resolve", otherJunior, spec(with(mine(), suspended)), nil, http.StatusForbidden},
		{"resolve suspended by assignee is 409", "PUT", "/resolve", assignee, spec(with(mine(), suspended)), nil, http.StatusConflict},
		{"resolve solved by assignee is 409", "PUT", "/resolve", assignee, spec(with(mine(), status(ticketStatusSolved))), nil, http.StatusConflict},

		// client approve
		{"approve missing", "PUT", "/client_approve", owner, nil, nil, http.StatusNotFound},
		{"approve foreign ticket by client is 404", "PUT", "/client_approve", stranger, spec(with(mine(), status(ticketStatusSolved))), nil, http.StatusNotFound},
		{"approve by staff non-owner is 403", "PUT", "/client_approve", assignee, spec(with(mine(), status(ticketStatusSolved))), nil, http.StatusForbidden},
		{"approve open ticket by owner is 409", "PUT", "/client_approve", owner, spec(mine()), nil, http.StatusConflict},

		// close
		{"close missing is 404", "PUT", "/close", senior, nil, nil, http.StatusNotFound},
		{"close open ticket is 409", "PUT", "/close", senior, spec(mine()), nil, http.StatusConflict},

		// handover create
		{"handover by client is 403 at the route", "POST", "/handover", owner, spec(mine()), handoverBody, http.StatusForbidden},
		{"handover by a client assignee is 403 at the route", "POST", "/handover", legacyClientAssignee, spec(ticketSpec{owner: owner.ID, assignee: legacyClientAssignee.ID}), handoverBody, http.StatusForbidden},
		{"handover missing", "POST", "/handover", assignee, nil, handoverBody, http.StatusNotFound},
		{"handover suspended by non-assignee is 403", "POST", "/handover", otherJunior, spec(with(mine(), suspended)), handoverBody, http.StatusForbidden},
		{"handover suspended by assignee is 409", "POST", "/handover", assignee, spec(with(mine(), suspended)), handoverBody, http.StatusConflict},

		// trash
		{"trash missing", "PUT", "/trash", owner, nil, nil, http.StatusNotFound},
		{"trash foreign ticket by client is 404", "PUT", "/trash", stranger, spec(open()), nil, http.StatusNotFound},
		{"trash by assigned junior without ownership is 403", "PUT", "/trash", assignee, spec(mine()), nil, http.StatusForbidden},
		{"trash already trashed foreign ticket by junior is 404", "PUT", "/trash", assignee, spec(with(mine(), trashed)), nil, http.StatusNotFound},
		{"trash already trashed by owner is 409", "PUT", "/trash", owner, spec(with(open(), trashed)), nil, http.StatusConflict},
		{"DELETE foreign ticket by client is 404", "DELETE", "", stranger, spec(open()), nil, http.StatusNotFound},

		// restore
		{"restore missing", "PUT", "/restore", owner, nil, nil, http.StatusNotFound},
		{"restore foreign trashed ticket by client is 404", "PUT", "/restore", stranger, spec(with(open(), trashed)), nil, http.StatusNotFound},
		{"restore foreign live ticket by client is 404", "PUT", "/restore", stranger, spec(open()), nil, http.StatusNotFound},
		{"restore live ticket by assigned junior without ownership is 403", "PUT", "/restore", assignee, spec(mine()), nil, http.StatusForbidden},
		{"restore live ticket by owner is 409", "PUT", "/restore", owner, spec(open()), nil, http.StatusConflict},

		// permanent delete
		{"permanent missing", "PUT", "/permanent", owner, nil, nil, http.StatusNotFound},
		{"permanent foreign live ticket by client is 404", "PUT", "/permanent", stranger, spec(open()), nil, http.StatusNotFound},
		{"permanent live ticket by assigned junior without ownership is 403", "PUT", "/permanent", assignee, spec(mine()), nil, http.StatusForbidden},
		{"permanent live ticket by owner is 409", "PUT", "/permanent", owner, spec(open()), nil, http.StatusConflict},
	}

	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			id := uuid.New()
			var before database.Ticket
			if tc.ticket != nil {
				before = e.ticket(*tc.ticket)
				id = before.ID
			}
			var body any
			if tc.body != nil {
				body = tc.body(id)
			}
			got, out := e.do(tc.method, "/api/tickets/"+id.String()+tc.action, tc.caller, body)
			if got != tc.want {
				t.Fatalf("status = %d, want %d; body=%s", got, tc.want, out)
			}
			if tc.ticket != nil && got >= 400 {
				after := e.load(id)
				if after.Status != before.Status || after.AssignedTo != before.AssignedTo ||
					after.IsSuspended != before.IsSuspended || after.DeletedAt.Valid != before.DeletedAt.Valid {
					t.Fatalf("rejected request changed the ticket: before=%+v after=%+v", before, after)
				}
			}
		})
	}
}

// TestCapExceededIsConflictPG pins 409 for a cap failure on every assignment
// path, while the assign race (ticket already assigned) stays 403.
func TestCapExceededIsConflictPG(t *testing.T) {
	e := newPGEnv(t)
	owner := e.user("client")
	full := e.user("junior")
	from := e.user("junior")
	senior := e.user("senior")
	e.setCap("junior", 1)
	_ = e.ticket(ticketSpec{owner: owner.ID, assignee: full.ID})

	t.Run("assign", func(t *testing.T) {
		tk := e.ticket(ticketSpec{owner: owner.ID})
		if got, out := e.do("PUT", "/api/tickets/"+tk.ID.String()+"/assign", full, nil); got != http.StatusConflict {
			t.Fatalf("status = %d, want 409; body=%s", got, out)
		}
	})
	t.Run("force-assign", func(t *testing.T) {
		tk := e.ticket(ticketSpec{owner: owner.ID})
		got, out := e.do("PUT", "/api/tickets/"+tk.ID.String()+"/force_assign", senior, map[string]any{"assigned_to": full.ID})
		if got != http.StatusConflict {
			t.Fatalf("status = %d, want 409; body=%s", got, out)
		}
	})
	t.Run("handover create", func(t *testing.T) {
		tk := e.ticket(ticketSpec{owner: owner.ID, assignee: from.ID})
		got, out := e.do("POST", "/api/tickets/"+tk.ID.String()+"/handover", from, map[string]any{"to_user": full.ID})
		if got != http.StatusConflict {
			t.Fatalf("status = %d, want 409; body=%s", got, out)
		}
	})
	t.Run("handover accept", func(t *testing.T) {
		helper := e.user("senior")
		tk := e.ticket(ticketSpec{owner: owner.ID, assignee: helper.ID})
		h := e.handover(tk.ID, helper.ID, full.ID)
		got, out := e.do("POST", "/api/handovers/"+h.ID.String()+"/respond", full, map[string]any{"status": handoverStatusAccepted})
		if got != http.StatusConflict {
			t.Fatalf("status = %d, want 409; body=%s", got, out)
		}
	})
}

// TestUserCreateDuplicateEmailPG pins 409 for a duplicate email.
func TestUserCreateDuplicateEmailPG(t *testing.T) {
	e := newPGEnv(t)
	admin := e.user("admin")
	body := map[string]any{"email": "dup@test.com", "password": "Secretpassword123!", "role": "junior"}
	if got, out := e.do("POST", "/api/users", admin, body); got != http.StatusCreated {
		t.Fatalf("first create = %d; body=%s", got, out)
	}
	if got, out := e.do("POST", "/api/users", admin, body); got != http.StatusConflict {
		t.Fatalf("duplicate create = %d, want 409; body=%s", got, out)
	}
}
