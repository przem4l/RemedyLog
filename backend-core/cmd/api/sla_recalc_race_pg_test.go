package main

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/przem4l/remedylog/internal/database"
)

// listUnassignedHook is a Querier that runs a hook right after
// ListUnassignedActiveTicketsByPriority has read its rows, so a competing
// change commits between the SLA recalculation's SELECT and its UPDATEs.
type listUnassignedHook struct {
	database.Querier
	after func()
	fired *atomic.Bool
}

func (h listUnassignedHook) ListUnassignedActiveTicketsByPriority(ctx context.Context, priority string) ([]database.Ticket, error) {
	rows, err := h.Querier.ListUnassignedActiveTicketsByPriority(ctx, priority)
	if h.fired.CompareAndSwap(false, true) {
		h.after()
	}
	return rows, err
}

// TestSLAPolicyChangeSkipsTicketsChangedAfterListPG: an SLA policy change
// rewrites the deadline of unassigned active tickets of that priority. It
// lists them, then updates each one. A ticket that is claimed or resolved
// after the list (READ COMMITTED: the UPDATE sees the committed change) is
// no longer an unassigned active ticket and must keep its deadline;
// otherwise the claim's deadline is silently rewritten and a later resume's
// compare-and-set on sla_deadline answers 409.
func TestSLAPolicyChangeSkipsTicketsChangedAfterListPG(t *testing.T) {
	env := newPGEnv(t)
	client, senior := env.user("client"), env.user("senior")
	original := time.Date(2030, time.January, 8, 10, 0, 0, 0, time.UTC)

	for _, tc := range []struct {
		name   string
		change string // SQL run in the window, $1 = ticket id, $2 = tech id
	}{
		{"claimed", `UPDATE tickets SET assigned_to = $2 WHERE id = $1`},
		{"claimed and resolved", `UPDATE tickets SET assigned_to = $2, status = 'Solved' WHERE id = $1`},
		{"resolved while unassigned", `UPDATE tickets SET status = 'Solved' WHERE id = $1 AND $2::uuid IS NOT NULL`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tech := env.user("junior")
			changed := env.ticket(ticketSpec{owner: client.ID, deadline: original})
			untouched := env.ticket(ticketSpec{owner: client.ID, deadline: original})
			fired := new(atomic.Bool)
			restore := env.injectFailure(func(q database.Querier) database.Querier {
				return listUnassignedHook{Querier: q, fired: fired, after: func() {
					if _, err := env.db.Exec(tc.change, changed.ID, tech.ID); err != nil {
						panic(err)
					}
				}}
			})
			code, body := env.do(http.MethodPut, "/api/sla/medium", senior, map[string]int32{"deadline_hours": 40})
			restore()
			if !fired.Load() {
				t.Fatal("hook did not run")
			}
			if code != http.StatusOK {
				t.Fatalf("status = %d, want 200; %s", code, body)
			}
			if got := env.load(changed.ID).SlaDeadline.Time; !got.Equal(original) {
				t.Errorf("changed ticket sla_deadline = %v, want unchanged %v", got.UTC(), original)
			}
			// Control: the ticket nobody touched is recalculated.
			if got := env.load(untouched.ID).SlaDeadline.Time; got.Equal(original) {
				t.Errorf("untouched unassigned ticket kept %v, want a recalculated deadline", got.UTC())
			}
		})
	}
}
