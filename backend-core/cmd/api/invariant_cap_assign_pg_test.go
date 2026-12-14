package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
)

// invariantCall is one HTTP request a concurrency test sends from its own
// goroutine. The request must not call t.Fatal, so errors come back in the
// result and the test goroutine reports them.
type invariantCall struct {
	method, path, bearer string
	body                 any
}

type invariantResult struct {
	code int
	body []byte
	err  error
}

func invariantSend(baseURL string, c invariantCall) invariantResult {
	var rdr io.Reader
	if c.body != nil {
		b, err := json.Marshal(c.body)
		if err != nil {
			return invariantResult{err: err}
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(c.method, baseURL+c.path, rdr)
	if err != nil {
		return invariantResult{err: err}
	}
	req.Header.Set("Authorization", "Bearer "+c.bearer)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return invariantResult{err: err}
	}
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	return invariantResult{code: res.StatusCode, body: out, err: err}
}

// invariantRace starts one goroutine per call, waits until every goroutine
// is parked on the start signal, releases them together, and returns the
// results in call order once all have finished.
func invariantRace(t *testing.T, baseURL string, calls []invariantCall) []invariantResult {
	t.Helper()
	results := make([]invariantResult, len(calls))
	start := make(chan struct{})
	var ready, done sync.WaitGroup
	for i, c := range calls {
		ready.Add(1)
		done.Add(1)
		go func() {
			defer done.Done()
			ready.Done()
			<-start
			results[i] = invariantSend(baseURL, c)
		}()
	}
	ready.Wait()
	close(start)
	done.Wait()
	for i, r := range results {
		if r.err != nil {
			t.Fatalf("call %d %s %s: %v", i, calls[i].method, calls[i].path, r.err)
		}
	}
	return results
}

func invariantBearer(t *testing.T, u database.User) string {
	t.Helper()
	token, err := auth.MakeJWT(u.ID, u.TokenVersion, pgEnvJWTSecret, time.Hour)
	if err != nil {
		t.Fatalf("jwt: %v", err)
	}
	return token
}

func (e *pgEnv) invariantCount(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow(query, args...).Scan(&n); err != nil {
		e.t.Fatalf("count: %v", err)
	}
	return n
}

func (e *pgEnv) invariantActive(userID uuid.UUID) int {
	e.t.Helper()
	return e.invariantCount(`SELECT COUNT(*) FROM tickets WHERE assigned_to = $1
		AND status NOT IN ('Solved', 'Client Approved', 'Closed') AND deleted_at IS NULL`, userID)
}

// TestInvariantClaimRaceOneWinnerPG: N staff users claim the same unassigned
// ticket at once. The `assigned_to IS NULL` guard lets exactly one through;
// every other claim is 403, never an overwrite, and only the winner's claim
// is audited.
func TestInvariantClaimRaceOneWinnerPG(t *testing.T) {
	const n = 10
	e := newPGEnv(t)
	owner := e.user("client")
	ticket := e.ticket(ticketSpec{owner: owner.ID})

	roles := []string{"junior", "mid", "senior", "admin"}
	users := make([]database.User, n)
	calls := make([]invariantCall, n)
	for i := range users {
		users[i] = e.user(roles[i%len(roles)])
		calls[i] = invariantCall{method: http.MethodPut, path: "/api/tickets/" + ticket.ID.String() + "/assign", bearer: invariantBearer(t, users[i])}
	}

	results := invariantRace(t, e.srv.URL, calls)

	winner := -1
	for i, r := range results {
		switch r.code {
		case http.StatusOK:
			if winner != -1 {
				t.Fatalf("second winner: calls %d and %d both got 200", winner, i)
			}
			winner = i
		case http.StatusForbidden:
		default:
			t.Fatalf("call %d (%s): status = %d, want 200 or 403; body=%s", i, users[i].Role, r.code, r.body)
		}
	}
	if winner == -1 {
		t.Fatalf("no claim succeeded: %v", invariantCodes(results))
	}

	got := e.load(ticket.ID)
	if !got.AssignedTo.Valid || got.AssignedTo.UUID != users[winner].ID {
		t.Fatalf("ticket assigned_to = %v, want the winner %s", got.AssignedTo, users[winner].ID)
	}
	if a := e.invariantCount(`SELECT COUNT(*) FROM audit_logs WHERE ticket_id = $1 AND action = 'TICKET_ASSIGNED'`, ticket.ID); a != 1 {
		t.Fatalf("TICKET_ASSIGNED audit rows = %d, want 1", a)
	}
	if a := e.invariantCount(`SELECT COUNT(*) FROM audit_logs WHERE ticket_id = $1 AND action = 'TICKET_ASSIGNED' AND user_id = $2`, ticket.ID, users[winner].ID); a != 1 {
		t.Fatalf("the audit row is not the winner's")
	}
}

// TestInvariantCapHoldsUnderConcurrentAssignPG: requests that would put one
// user over the role cap run at once. The user row lock serializes them, so
// exactly cap succeed and the rest are 409; the active count never
// overshoots. The force-assign variant mixes the user's own claims with a
// senior force-assigning tickets to the same user.
func TestInvariantCapHoldsUnderConcurrentAssignPG(t *testing.T) {
	const capLimit = 3
	e := newPGEnv(t)
	owner := e.user("client")
	senior := e.user("senior")
	e.setCap("junior", capLimit)

	for _, tc := range []struct {
		name         string
		claims, sets int
	}{
		{"claims only", 10, 0},
		{"claims and force-assigns", 5, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tech := e.user("junior")
			techBearer, seniorBearer := invariantBearer(t, tech), invariantBearer(t, senior)
			var calls []invariantCall
			var tickets []uuid.UUID
			for i := 0; i < tc.claims+tc.sets; i++ {
				id := e.ticket(ticketSpec{owner: owner.ID}).ID
				tickets = append(tickets, id)
				if i < tc.claims {
					calls = append(calls, invariantCall{method: http.MethodPut, path: "/api/tickets/" + id.String() + "/assign", bearer: techBearer})
				} else {
					calls = append(calls, invariantCall{method: http.MethodPut, path: "/api/tickets/" + id.String() + "/force_assign", bearer: seniorBearer, body: map[string]any{"assigned_to": tech.ID}})
				}
			}

			results := invariantRace(t, e.srv.URL, calls)

			ok := 0
			for i, r := range results {
				assigned := e.load(tickets[i]).AssignedTo
				switch r.code {
				case http.StatusOK:
					ok++
					if !assigned.Valid || assigned.UUID != tech.ID {
						t.Errorf("call %d got 200 but ticket assigned_to = %v", i, assigned)
					}
				case http.StatusConflict:
					if assigned.Valid {
						t.Errorf("call %d got 409 but ticket is assigned to %s", i, assigned.UUID)
					}
				default:
					t.Fatalf("call %d %s: status = %d, want 200 or 409; body=%s", i, calls[i].path, r.code, r.body)
				}
			}
			if ok != capLimit {
				t.Fatalf("successful assignments = %d, want exactly the cap %d; codes=%v", ok, capLimit, invariantCodes(results))
			}
			if active := e.invariantActive(tech.ID); active != capLimit {
				t.Fatalf("active tickets of the user = %d, want %d", active, capLimit)
			}
		})
	}
}

func invariantCodes(results []invariantResult) string {
	var b bytes.Buffer
	for i, r := range results {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprint(&b, r.code)
	}
	return b.String()
}
