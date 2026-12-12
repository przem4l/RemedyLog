package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

// holdUserLock opens a transaction that holds the user's row lock, as a
// concurrent claim would between LockUserForUpdate and COMMIT. fill runs
// inside it before commit.
func (e *pgEnv) holdUserLock(t *testing.T, userID uuid.UUID) (commit func(fill string, args ...any)) {
	t.Helper()
	tx, err := e.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.Exec(`SELECT id FROM users WHERE id = $1 FOR UPDATE`, userID); err != nil {
		t.Fatalf("lock: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	return func(fill string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(fill, args...); err != nil {
			t.Fatalf("fill: %v", err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatalf("commit: %v", err)
		}
	}
}

type pgResult struct {
	code int
	body []byte
}

func (e *pgEnv) doAsync(method, path string, caller uuid.UUID, body any) <-chan pgResult {
	u := e.mustUser(caller)
	out := make(chan pgResult, 1)
	go func() {
		code, b := e.do(method, path, u, body)
		out <- pgResult{code, b}
	}()
	return out
}

func assertBlocked(t *testing.T, ch <-chan pgResult) {
	t.Helper()
	select {
	case r := <-ch:
		t.Fatalf("request finished while the assignee row was locked: %d %s", r.code, r.body)
	case <-time.After(300 * time.Millisecond):
	}
}

const fillAssignedTicket = `INSERT INTO tickets (id, created_at, updated_at, title, description, status, user_id, category, priority, assigned_to)
	VALUES (gen_random_uuid(), NOW(), NOW(), 'race', 'race', 'Open', $1, 'Hardware', 'Low', $2)`

// TestRestoreWaitsForAssigneeLockPG: restore takes the assignee's row lock, so
// a claim that commits first is counted and the restored ticket comes back
// unassigned instead of pushing the assignee over the cap.
func TestRestoreWaitsForAssigneeLockPG(t *testing.T) {
	e := newPGEnv(t)
	owner := e.user("client")
	tech := e.user("junior")
	e.setCap("junior", 1)
	trashed := e.ticket(ticketSpec{owner: owner.ID, assignee: tech.ID, trashed: true})

	commit := e.holdUserLock(t, tech.ID)
	res := e.doAsync("PUT", "/api/tickets/"+trashed.ID.String()+"/restore", owner.ID, nil)
	assertBlocked(t, res)
	commit(fillAssignedTicket, owner.ID, tech.ID)

	r := <-res
	if r.code != http.StatusOK {
		t.Fatalf("restore = %d; body=%s", r.code, r.body)
	}
	var got Ticket
	if err := json.Unmarshal(r.body, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.AssignedTo != nil {
		t.Fatalf("restored ticket assigned to %v; the assignee is over the cap", *got.AssignedTo)
	}
}

// TestDemotionWaitsForAssigneeLockPG: demotion takes the same row lock, so a
// claim that commits first is counted and the demotion is refused.
func TestDemotionWaitsForAssigneeLockPG(t *testing.T) {
	e := newPGEnv(t)
	owner := e.user("client")
	admin := e.user("admin")
	tech := e.user("junior")

	commit := e.holdUserLock(t, tech.ID)
	res := e.doAsync("PUT", "/api/users/"+tech.ID.String()+"/role", admin.ID, map[string]any{"role": "client"})
	assertBlocked(t, res)
	commit(fillAssignedTicket, owner.ID, tech.ID)

	if r := <-res; r.code != http.StatusConflict {
		t.Fatalf("demotion = %d, want 409; body=%s", r.code, r.body)
	}
	if u := e.mustUser(tech.ID); u.Role != "junior" {
		t.Fatalf("role = %q, want junior", u.Role)
	}
}
