package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
	"golang.org/x/crypto/bcrypt"
)

func TestSeedEnabled(t *testing.T) {
	t.Parallel()

	cases := []struct {
		value string
		want  bool
	}{
		{value: "", want: false},
		{value: "0", want: false},
		{value: "false", want: false},
		{value: "1", want: true},
		{value: "true", want: true},
		{value: "TRUE", want: true},
		{value: " yes ", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			t.Parallel()
			if got := seedEnabled(tc.value); got != tc.want {
				t.Fatalf("seedEnabled(%q) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}

func TestSeedDemoIgnoredInProduction(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := seedDemo(context.Background(), nil, "production", logger); err != nil {
		t.Fatalf("production seed: %v", err)
	}
}

func TestSeedDemo(t *testing.T) {
	ctx := context.Background()
	db := openSeedDB(t, ctx)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	if err := seedDemo(ctx, db, "development", logger); err != nil {
		t.Fatalf("first seed: %v", err)
	}

	assertDemoLab(t, ctx, db)

	var clientID uuid.UUID
	var originalHash string
	err := db.QueryRowContext(ctx, `SELECT id, hashed_password FROM users WHERE email = $1`, "client@ghost.local").Scan(&clientID, &originalHash)
	if err != nil {
		t.Fatalf("load client: %v", err)
	}

	// A restart adds back a demo ticket that is missing (here one with a
	// pending handover) and leaves the others in place.
	var removed demoTicket
	for _, tk := range demoTickets() {
		if tk.handoverTo != "" {
			removed = tk
			break
		}
	}
	var removedID uuid.UUID
	if err := db.QueryRowContext(ctx, `DELETE FROM tickets WHERE title = $1 RETURNING id`, removed.title).Scan(&removedID); err != nil {
		t.Fatalf("delete demo ticket %q: %v", removed.title, err)
	}
	keptIDs := demoTicketIDs(t, ctx, db)

	if err := seedDemo(ctx, db, "development", logger); err != nil {
		t.Fatalf("second seed: %v", err)
	}
	assertDemoLab(t, ctx, db)

	afterIDs := demoTicketIDs(t, ctx, db)
	readded, ok := afterIDs[removed.title]
	if !ok || readded == removedID {
		t.Fatalf("restart did not add back %q (id %v, deleted id %v)", removed.title, readded, removedID)
	}
	for title, id := range keptIDs {
		if afterIDs[title] != id {
			t.Fatalf("restart replaced existing demo ticket %q", title)
		}
	}

	var secondHash string
	err = db.QueryRowContext(ctx, `SELECT hashed_password FROM users WHERE email = $1`, "client@ghost.local").Scan(&secondHash)
	if err != nil {
		t.Fatalf("reload client hash: %v", err)
	}
	if secondHash != originalHash {
		t.Fatalf("existing user password hash changed")
	}
}

func TestSeedDemoLeavesExistingUserUntouched(t *testing.T) {
	ctx := context.Background()
	db := openSeedDB(t, ctx)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	existingID := uuid.New()
	existingHash, err := bcrypt.GenerateFromPassword([]byte("keep-me"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO users (id, created_at, updated_at, email, hashed_password, role, requires_password_change)
		VALUES ($1, NOW(), NOW(), 'client@ghost.local', $2, 'client', TRUE)
	`, existingID, string(existingHash))
	if err != nil {
		t.Fatalf("insert existing client: %v", err)
	}

	if err := seedDemo(ctx, db, "development", logger); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var gotID uuid.UUID
	var gotHash string
	var role string
	var requiresChange bool
	err = db.QueryRowContext(ctx, `
		SELECT id, hashed_password, role, requires_password_change
		FROM users WHERE email = $1
	`, "client@ghost.local").Scan(&gotID, &gotHash, &role, &requiresChange)
	if err != nil {
		t.Fatalf("load client: %v", err)
	}
	if gotID != existingID {
		t.Fatalf("user id = %s, want %s", gotID, existingID)
	}
	if gotHash != string(existingHash) {
		t.Fatalf("hashed password changed")
	}
	if role != "client" || !requiresChange {
		t.Fatalf("role=%q requires_password_change=%v", role, requiresChange)
	}

	var others int
	err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE email LIKE $1`, "%@ghost.local").Scan(&others)
	if err != nil {
		t.Fatalf("count ghost users: %v", err)
	}
	if others != demoGhostEmails() {
		t.Fatalf("ghost users = %d, want %d", others, demoGhostEmails())
	}
}

func TestDemoCatalog(t *testing.T) {
	t.Parallel()

	titles := map[string]struct{}{}
	openAssigned := map[string]int{}
	caps := map[string]int{"junior": 3, "mid": 5, "senior": 10, "admin": 999}
	for _, ticket := range demoTickets() {
		if _, dup := titles[ticket.title]; dup {
			t.Fatalf("duplicate demo title %q", ticket.title)
		}
		titles[ticket.title] = struct{}{}
		if ticket.assignee != "" && ticket.status == "Open" {
			openAssigned[ticket.assignee]++
		}
		if ticket.handoverTo != "" && ticket.assignee == "" {
			t.Fatalf("handover on unassigned ticket %q", ticket.title)
		}
	}
	if len(titles) != len(demoTickets()) {
		t.Fatalf("titles = %d, tickets = %d", len(titles), len(demoTickets()))
	}
	for role, n := range openAssigned {
		cap, ok := caps[role]
		if !ok {
			t.Fatalf("open assigned to unknown role %q", role)
		}
		if n > cap {
			t.Fatalf("open assigned to %s = %d, cap %d", role, n, cap)
		}
	}
}

func assertDemoLab(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()

	var userCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE email LIKE $1`, "%@ghost.local").Scan(&userCount); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if userCount != demoGhostEmails() {
		t.Fatalf("users = %d, want %d", userCount, demoGhostEmails())
	}

	for _, role := range demoRoles {
		assertGhostUser(t, ctx, db, role, role)
	}
	for _, local := range extraDemoClients {
		assertGhostUser(t, ctx, db, local, "client")
	}

	var ticketCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tickets WHERE title LIKE $1`, demoTicketPrefix+"%").Scan(&ticketCount); err != nil {
		t.Fatalf("count tickets: %v", err)
	}
	if ticketCount != len(demoTickets()) {
		t.Fatalf("demo tickets = %d, want %d", ticketCount, len(demoTickets()))
	}

	wantStatus := map[string]int{
		"Open":            0,
		"Solved":          0,
		"Client Approved": 0,
		"Closed":          0,
	}
	for _, ticket := range demoTickets() {
		wantStatus[ticket.status]++
	}
	rows, err := db.QueryContext(ctx, `SELECT status, COUNT(*) FROM tickets WHERE title LIKE $1 GROUP BY status`, demoTicketPrefix+"%")
	if err != nil {
		t.Fatalf("status counts: %v", err)
	}
	defer rows.Close()
	gotStatus := map[string]int{}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			t.Fatalf("scan status: %v", err)
		}
		gotStatus[status] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("status rows: %v", err)
	}
	for status, n := range wantStatus {
		if gotStatus[status] != n {
			t.Fatalf("status %q count = %d, want %d", status, gotStatus[status], n)
		}
	}

	wantSuspended := 0
	wantPending := 0
	wantUnassigned := 0
	for _, ticket := range demoTickets() {
		if ticket.suspended {
			wantSuspended++
		}
		if ticket.handoverTo != "" {
			wantPending++
		}
		if ticket.assignee == "" && ticket.status == "Open" {
			wantUnassigned++
		}
	}

	var suspended int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tickets WHERE title LIKE $1 AND is_suspended`, demoTicketPrefix+"%").Scan(&suspended); err != nil {
		t.Fatalf("count suspended: %v", err)
	}
	if suspended != wantSuspended {
		t.Fatalf("suspended tickets = %d, want %d", suspended, wantSuspended)
	}

	var pending int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM ticket_handovers h
		JOIN tickets t ON t.id = h.ticket_id
		WHERE t.title LIKE $1 AND h.status = 'Pending'
	`, demoTicketPrefix+"%").Scan(&pending); err != nil {
		t.Fatalf("count handovers: %v", err)
	}
	if pending != wantPending {
		t.Fatalf("pending handovers = %d, want %d", pending, wantPending)
	}

	var unassigned int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM tickets
		WHERE title LIKE $1 AND assigned_to IS NULL AND status = 'Open'
	`, demoTicketPrefix+"%").Scan(&unassigned); err != nil {
		t.Fatalf("count unassigned: %v", err)
	}
	if unassigned != wantUnassigned {
		t.Fatalf("unassigned open tickets = %d, want %d", unassigned, wantUnassigned)
	}

	var routes int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM routing_rules`).Scan(&routes); err != nil {
		t.Fatalf("count routing: %v", err)
	}
	if routes != len(demoRoutingRules()) {
		t.Fatalf("routing rules = %d, want %d", routes, len(demoRoutingRules()))
	}

	var vip int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM vip_routings`).Scan(&vip); err != nil {
		t.Fatalf("count VIP: %v", err)
	}
	if vip != len(demoVIPRoutes()) {
		t.Fatalf("VIP routes = %d, want %d", vip, len(demoVIPRoutes()))
	}
}

func assertGhostUser(t *testing.T, ctx context.Context, db *sql.DB, local, wantRole string) {
	t.Helper()
	email := local + "@ghost.local"
	var hash string
	var requiresChange bool
	var gotRole string
	err := db.QueryRowContext(ctx, `
		SELECT hashed_password, requires_password_change, role FROM users WHERE email = $1
	`, email).Scan(&hash, &requiresChange, &gotRole)
	if err != nil {
		t.Fatalf("user %s: %v", email, err)
	}
	if gotRole != wantRole {
		t.Fatalf("%s role = %q, want %q", email, gotRole, wantRole)
	}
	if requiresChange {
		t.Fatalf("%s requires password change", email)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(local)); err != nil {
		t.Fatalf("%s password %q does not match hash: %v", email, local, err)
	}
}

func openSeedDB(t *testing.T, ctx context.Context) *sql.DB {
	t.Helper()

	postgresContainer, err := postgres.Run(ctx,
		testPostgresImage,
		postgres.WithDatabase("testdb"),
		postgres.WithUsername("user"),
		postgres.WithPassword("password"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(60*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("Failed to start container: %v", err)
	}
	t.Cleanup(func() {
		if err := postgresContainer.Terminate(ctx); err != nil {
			t.Errorf("Failed to terminate container: %v", err)
		}
	})

	connStr, err := postgresContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("Failed to get connection string: %v", err)
	}

	db, err := sql.Open("postgres", connStr)
	if err != nil {
		t.Fatalf("Failed to connect to db: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})

	if err := db.Ping(); err != nil {
		t.Fatalf("Failed to ping db: %v", err)
	}

	err = filepath.WalkDir("../../sql/schema", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".sql") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		parts := strings.Split(string(content), "-- +goose Down")
		if len(parts) == 0 {
			return nil
		}
		if _, err = db.Exec(parts[0]); err != nil {
			return fmt.Errorf("error executing %s: %v", path, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Failed to run migrations: %v", err)
	}
	return db
}

// demoTicketIDs maps each demo ticket title to its id.
func demoTicketIDs(t *testing.T, ctx context.Context, db *sql.DB) map[string]uuid.UUID {
	t.Helper()
	rows, err := db.QueryContext(ctx, `SELECT title, id FROM tickets WHERE title LIKE $1`, demoTicketPrefix+"%")
	if err != nil {
		t.Fatalf("list demo tickets: %v", err)
	}
	defer rows.Close()
	out := map[string]uuid.UUID{}
	for rows.Next() {
		var title string
		var id uuid.UUID
		if err := rows.Scan(&title, &id); err != nil {
			t.Fatalf("scan demo ticket: %v", err)
		}
		out[title] = id
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list demo tickets: %v", err)
	}
	return out
}
