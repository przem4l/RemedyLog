package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
)

// pgEnv is a real-Postgres test environment: the full router with a real
// transaction runner, so SQL guards, row locks, and handler ordering run as
// in production.
type pgEnv struct {
	t   *testing.T
	db  *sql.DB
	q   *database.Queries
	cfg *apiConfig
	srv *httptest.Server
}

const pgEnvJWTSecret = "pg-env-test-secret"

func newPGEnv(t *testing.T) *pgEnv {
	t.Helper()
	return newPGEnvOn(t, openTxTestDB(t))
}

// newPGEnvOn builds a pgEnv on an already prepared database.
func newPGEnvOn(t *testing.T, db *sql.DB) *pgEnv {
	t.Helper()
	cfg := &apiConfig{
		DB:        database.New(db),
		runTx:     sqlTxRunner(db),
		lockDB:    db,
		Logger:    slog.New(slog.NewJSONHandler(io.Discard, nil)),
		JWTSecret: pgEnvJWTSecret,
	}
	srv := httptest.NewServer(cfg.SetupRouter())
	t.Cleanup(srv.Close)
	return &pgEnv{t: t, db: db, q: database.New(db), cfg: cfg, srv: srv}
}

func (e *pgEnv) user(role string) database.User {
	e.t.Helper()
	id := uuid.New()
	email := fmt.Sprintf("%s-%s@test.com", role, id.String()[:8])
	_, err := e.db.Exec(`INSERT INTO users (id, created_at, updated_at, email, hashed_password, role, requires_password_change)
		VALUES ($1, NOW(), NOW(), $2, 'x', $3, FALSE)`, id, email, role)
	if err != nil {
		e.t.Fatalf("insert %s user: %v", role, err)
	}
	u, err := e.q.GetUserById(context.Background(), id)
	if err != nil {
		e.t.Fatalf("load user: %v", err)
	}
	return u
}

func (e *pgEnv) setRole(id uuid.UUID, role string) {
	e.t.Helper()
	if _, err := e.db.Exec(`UPDATE users SET role = $2 WHERE id = $1`, id, role); err != nil {
		e.t.Fatalf("set role: %v", err)
	}
}

func (e *pgEnv) setCap(role string, limit int) {
	e.t.Helper()
	if _, err := e.db.Exec(`UPDATE role_settings SET max_concurrent_tickets = $2 WHERE role_name = $1`, role, limit); err != nil {
		e.t.Fatalf("set cap: %v", err)
	}
}

// ticketSpec describes the stored state of a fixture ticket.
type ticketSpec struct {
	owner       uuid.UUID
	assignee    uuid.UUID // uuid.Nil = unassigned
	status      string    // "" = Open
	suspended   bool
	suspendedAt time.Time // used when suspended; zero = now - 1h
	trashed     bool
	category    string
	deadline    time.Time // zero = now + 4h
}

func (e *pgEnv) ticket(s ticketSpec) database.Ticket {
	e.t.Helper()
	ctx := context.Background()
	if s.status == "" {
		s.status = ticketStatusOpen
	}
	if s.category == "" {
		s.category = "Hardware"
	}
	if s.deadline.IsZero() {
		s.deadline = time.Now().Add(4 * time.Hour)
	}
	var assignee uuid.NullUUID
	if s.assignee != uuid.Nil {
		assignee = uuid.NullUUID{UUID: s.assignee, Valid: true}
	}
	created, err := e.q.CreateTicket(ctx, database.CreateTicketParams{
		Title:       "fixture " + uuid.NewString()[:8],
		Description: "fixture",
		UserID:      s.owner,
		Category:    s.category,
		Priority:    ticketPriorityMedium,
		SlaDeadline: sql.NullTime{Time: s.deadline, Valid: true},
		AssignedTo:  assignee,
	})
	if err != nil {
		e.t.Fatalf("create ticket: %v", err)
	}
	var suspendedAt sql.NullTime
	if s.suspended {
		if s.suspendedAt.IsZero() {
			s.suspendedAt = time.Now().Add(-time.Hour)
		}
		suspendedAt = sql.NullTime{Time: s.suspendedAt, Valid: true}
	}
	var deletedAt sql.NullTime
	if s.trashed {
		deletedAt = sql.NullTime{Time: time.Now(), Valid: true}
	}
	_, err = e.db.Exec(`UPDATE tickets SET status = $2, is_suspended = $3, suspended_at = $4, deleted_at = $5 WHERE id = $1`,
		created.ID, s.status, s.suspended, suspendedAt, deletedAt)
	if err != nil {
		e.t.Fatalf("shape ticket: %v", err)
	}
	return e.load(created.ID)
}

func (e *pgEnv) load(id uuid.UUID) database.Ticket {
	e.t.Helper()
	ticket, err := e.q.GetTicketById(context.Background(), id)
	if err != nil {
		e.t.Fatalf("load ticket: %v", err)
	}
	return ticket
}

func (e *pgEnv) handover(ticketID, from, to uuid.UUID) database.TicketHandover {
	e.t.Helper()
	h, err := e.q.CreateHandover(context.Background(), database.CreateHandoverParams{
		ID: uuid.New(), TicketID: ticketID, FromUser: from, ToUser: to,
	})
	if err != nil {
		e.t.Fatalf("create handover: %v", err)
	}
	return h
}

func (e *pgEnv) handoverStatus(id uuid.UUID) string {
	e.t.Helper()
	h, err := e.q.GetHandover(context.Background(), id)
	if err != nil {
		e.t.Fatalf("load handover: %v", err)
	}
	return h.Status
}

// do sends a request as caller through the router and returns the status
// and body.
func (e *pgEnv) do(method, path string, caller database.User, body any) (int, []byte) {
	e.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal: %v", err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, rdr)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	token, err := auth.MakeJWT(caller.ID, caller.TokenVersion, pgEnvJWTSecret, time.Hour)
	if err != nil {
		e.t.Fatalf("jwt: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, out
}

func (e *pgEnv) mustUser(id uuid.UUID) database.User {
	e.t.Helper()
	u, err := e.q.GetUserById(context.Background(), id)
	if err != nil {
		e.t.Fatalf("load user: %v", err)
	}
	return u
}
