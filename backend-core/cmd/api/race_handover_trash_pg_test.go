package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

// raceCompetitor returns a hook that sends the competing request c through
// the router and stores its result. The hook runs inside the first handler,
// after its read and before its write, so the competitor commits in that
// window every run.
func (e *pgEnv) raceCompetitor(c invariantCall, out *invariantResult) func() {
	return func() { *out = invariantSend(e.srv.URL, c) }
}

func respondCall(t *testing.T, h database.TicketHandover, to database.User, status string) invariantCall {
	return invariantCall{method: http.MethodPost, path: "/api/handovers/" + h.ID.String() + "/respond",
		bearer: invariantBearer(t, to), body: map[string]string{"status": status}}
}

// assertHandoverSettled checks the final state once exactly one response won:
// the handover status is the winner's and the ticket sits with the user that
// status implies.
func (e *pgEnv) assertHandoverSettled(t *testing.T, h database.TicketHandover, want string) {
	t.Helper()
	if got := e.handoverStatus(h.ID); got != want {
		t.Errorf("handover status = %s, want %s", got, want)
	}
	holder := h.FromUser
	if want == handoverStatusAccepted {
		holder = h.ToUser
	}
	if tk := e.load(h.TicketID); tk.AssignedTo.UUID != holder {
		t.Errorf("ticket assigned_to = %v, want %v for a %s handover", tk.AssignedTo.UUID, holder, want)
	}
}

// TestHandoverRespondRacePG: two responses to one Pending handover. The
// competing response commits after the first one read the handover as
// Pending; the first one must then lose with 409 and leave the state the
// winner wrote (Accepted with the ticket moved, or Rejected with the ticket
// still with the sender).
func TestHandoverRespondRacePG(t *testing.T) {
	env := newPGEnv(t)
	client := env.user("client")

	for _, tc := range []struct {
		name, first, competitor string
	}{
		{"accept loses to accept", handoverStatusAccepted, handoverStatusAccepted},
		{"accept loses to reject", handoverStatusAccepted, handoverStatusRejected},
		{"reject loses to accept", handoverStatusRejected, handoverStatusAccepted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from, to := env.user("junior"), env.user("mid")
			tk := env.ticket(ticketSpec{owner: client.ID, assignee: from.ID})
			h := env.handover(tk.ID, from.ID, to.ID)
			var won invariantResult
			done := env.casHook(0, nil, env.raceCompetitor(respondCall(t, h, to, tc.competitor), &won))
			code, body := env.do(http.MethodPost, "/api/handovers/"+h.ID.String()+"/respond", to, map[string]string{"status": tc.first})
			if !done() {
				t.Fatal("hook did not run")
			}
			if won.err != nil || won.code != http.StatusOK {
				t.Fatalf("competitor = %d %v, want 200; %s", won.code, won.err, won.body)
			}
			if code != http.StatusConflict {
				t.Fatalf("first response = %d, want 409; %s", code, body)
			}
			env.assertHandoverSettled(t, h, tc.competitor)
		})
	}

	// The same pairs released together, without a hook: whichever commits
	// first wins, the other is 409.
	for _, pair := range [][2]string{
		{handoverStatusAccepted, handoverStatusAccepted},
		{handoverStatusAccepted, handoverStatusRejected},
	} {
		t.Run("concurrent "+pair[0]+" and "+pair[1], func(t *testing.T) {
			for round := 0; round < 10; round++ {
				from, to := env.user("junior"), env.user("mid")
				tk := env.ticket(ticketSpec{owner: client.ID, assignee: from.ID})
				h := env.handover(tk.ID, from.ID, to.ID)
				results := invariantRace(t, env.srv.URL, []invariantCall{respondCall(t, h, to, pair[0]), respondCall(t, h, to, pair[1])})
				winner := -1
				for i, r := range results {
					switch r.code {
					case http.StatusOK:
						if winner != -1 {
							t.Fatalf("round %d: both responses got 200", round)
						}
						winner = i
					case http.StatusConflict:
					default:
						t.Fatalf("round %d call %d: status = %d, want 200 or 409; %s", round, i, r.code, r.body)
					}
				}
				if winner == -1 {
					t.Fatalf("round %d: no response won: %s", round, invariantCodes(results))
				}
				env.assertHandoverSettled(t, h, pair[winner])
			}
		})
	}
}

// TestTrashRestoreRacePG: trash, restore and permanent delete each read the
// ticket, check it, and then write with a guard on deleted_at. A competing
// request that commits after that read makes the guard match no row, and
// the late request answers 409 without changing what the winner wrote.
func TestTrashRestoreRacePG(t *testing.T) {
	env := newPGEnv(t)
	senior := env.user("senior")

	call := func(method, path string, u database.User) invariantCall {
		return invariantCall{method: method, path: path, bearer: invariantBearer(t, u)}
	}
	trashPath := func(id uuid.UUID) string { return "/api/tickets/" + id.String() + "/trash" }
	restorePath := func(id uuid.UUID) string { return "/api/tickets/" + id.String() + "/restore" }
	purgePath := func(id uuid.UUID) string { return "/api/tickets/" + id.String() + "/permanent" }

	for _, tc := range []struct {
		name          string
		trashed       bool
		first         func(id uuid.UUID) (string, string)
		competitor    func(id uuid.UUID) (string, string)
		competitorOK  int
		wantTrashed   bool
		wantGone      bool
		auditAction   string // written once, by the winner
		auditExpected int
	}{
		{
			name: "trash loses to trash", trashed: false,
			first:        func(id uuid.UUID) (string, string) { return http.MethodPut, trashPath(id) },
			competitor:   func(id uuid.UUID) (string, string) { return http.MethodPut, trashPath(id) },
			competitorOK: http.StatusNoContent, wantTrashed: true,
			auditAction: "TICKET_TRASHED", auditExpected: 1,
		},
		{
			name: "restore loses to restore", trashed: true,
			first:        func(id uuid.UUID) (string, string) { return http.MethodPut, restorePath(id) },
			competitor:   func(id uuid.UUID) (string, string) { return http.MethodPut, restorePath(id) },
			competitorOK: http.StatusOK, wantTrashed: false,
			auditAction: "TICKET_RESTORED", auditExpected: 1,
		},
		{
			name: "permanent delete loses to restore", trashed: true,
			first:        func(id uuid.UUID) (string, string) { return http.MethodDelete, purgePath(id) },
			competitor:   func(id uuid.UUID) (string, string) { return http.MethodPut, restorePath(id) },
			competitorOK: http.StatusOK, wantTrashed: false,
			auditAction: "TICKET_RESTORED", auditExpected: 1,
		},
		{
			name: "restore loses to permanent delete", trashed: true,
			first:        func(id uuid.UUID) (string, string) { return http.MethodPut, restorePath(id) },
			competitor:   func(id uuid.UUID) (string, string) { return http.MethodDelete, purgePath(id) },
			competitorOK: http.StatusNoContent, wantGone: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := env.user("client")
			tk := env.ticket(ticketSpec{owner: owner.ID, trashed: tc.trashed})
			cm, cp := tc.competitor(tk.ID)
			var won invariantResult
			// Read 1 is loadVisibleTicket, before any write.
			done := env.casHook(1, env.raceCompetitor(call(cm, cp, senior), &won), nil)
			fm, fp := tc.first(tk.ID)
			code, body := env.do(fm, fp, owner, nil)
			if !done() {
				t.Fatal("hook did not run")
			}
			if won.err != nil || won.code != tc.competitorOK {
				t.Fatalf("competitor = %d %v, want %d; %s", won.code, won.err, tc.competitorOK, won.body)
			}
			if code != http.StatusConflict {
				t.Fatalf("first request = %d, want 409; %s", code, body)
			}
			if tc.wantGone {
				if n := env.invariantCount(`SELECT COUNT(*) FROM tickets WHERE id = $1`, tk.ID); n != 0 {
					t.Fatalf("ticket still exists after the winning permanent delete")
				}
				return
			}
			if got := env.load(tk.ID); got.DeletedAt.Valid != tc.wantTrashed {
				t.Errorf("trashed = %v, want %v", got.DeletedAt.Valid, tc.wantTrashed)
			}
			if n := env.invariantCount(`SELECT COUNT(*) FROM audit_logs WHERE ticket_id = $1 AND action = $2`, tk.ID, tc.auditAction); n != tc.auditExpected {
				t.Errorf("%s audit rows = %d, want %d", tc.auditAction, n, tc.auditExpected)
			}
		})
	}
}

// TestHandoverAcceptCapRacePG: several handovers to one user are accepted at
// once while the user's role cap leaves room for fewer of them. The accepts
// lock the user row, so exactly the free slots succeed; every other accept is
// 409, rolls back (its handover stays Pending, its ticket stays with the
// sender), and the user's active count never exceeds the cap.
func TestHandoverAcceptCapRacePG(t *testing.T) {
	const capLimit, handovers = 2, 5
	env := newPGEnv(t)
	client := env.user("client")
	env.setCap("mid", capLimit)

	for round := 0; round < 5; round++ {
		to := env.user("mid")
		// One ticket already counts toward the cap.
		env.ticket(ticketSpec{owner: client.ID, assignee: to.ID})
		free := capLimit - 1
		var hs []database.TicketHandover
		var calls []invariantCall
		for i := 0; i < handovers; i++ {
			from := env.user("junior")
			tk := env.ticket(ticketSpec{owner: client.ID, assignee: from.ID})
			h := env.handover(tk.ID, from.ID, to.ID)
			hs = append(hs, h)
			calls = append(calls, respondCall(t, h, to, handoverStatusAccepted))
		}

		results := invariantRace(t, env.srv.URL, calls)

		ok := 0
		for i, r := range results {
			switch r.code {
			case http.StatusOK:
				ok++
				env.assertHandoverSettled(t, hs[i], handoverStatusAccepted)
			case http.StatusConflict:
				if !strings.Contains(string(r.body), (&UserLimitError{}).Error()) {
					t.Errorf("round %d call %d: 409 is not the cap error: %s", round, i, r.body)
				}
				env.assertHandoverSettled(t, hs[i], handoverStatusPending)
			default:
				t.Fatalf("round %d call %d: status = %d, want 200 or 409; %s", round, i, r.code, r.body)
			}
		}
		if ok != free {
			t.Fatalf("round %d: accepted = %d, want the %d free slot(s); codes=%s", round, ok, free, invariantCodes(results))
		}
		if active := env.invariantActive(to.ID); active != capLimit {
			t.Fatalf("round %d: active tickets of the target = %d, want the cap %d", round, active, capLimit)
		}
	}
}
