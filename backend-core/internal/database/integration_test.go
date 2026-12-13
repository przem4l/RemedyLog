package database

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

// testPostgresImage matches the image docker-compose.yml and k8s run, so
// tests see the same pg_timezone_names as production.
const testPostgresImage = "postgres:15.18"

func openIntegrationDB(t *testing.T) (*sql.DB, *Queries) {
	t.Helper()
	ctx := context.Background()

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
			t.Fatalf("Failed to terminate container: %v", err)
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
		db.Close()
	})

	if err := db.Ping(); err != nil {
		t.Fatalf("Failed to ping db: %v", err)
	}

	err = filepath.WalkDir("../../sql/schema", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".sql") {
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			parts := strings.Split(string(content), "-- +goose Down")
			if len(parts) > 0 {
				_, err = db.Exec(parts[0])
				if err != nil {
					return fmt.Errorf("error executing %s: %v", path, err)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Failed to run migrations: %v", err)
	}

	return db, New(db)
}

func TestIntegrationDB(t *testing.T) {
	_, queries := openIntegrationDB(t)

	user := CreateRandomUser(t, queries)
	if user.Email == "" {
		t.Errorf("Expected valid email, got empty string")
	}

	ticket := CreateRandomTicket(t, queries, user.ID)
	if ticket.Title == "" {
		t.Errorf("Expected valid title, got empty string")
	}
}

func TestGetAllTicketsBreachedFilter(t *testing.T) {
	db, queries := openIntegrationDB(t)
	ctx := context.Background()
	owner := CreateRandomUser(t, queries)
	tech := CreateRandomUser(t, queries)
	assignee := uuid.NullUUID{UUID: tech.ID, Valid: true}
	past := sql.NullTime{Time: time.Now().Add(-2 * time.Hour), Valid: true}
	future := sql.NullTime{Time: time.Now().Add(2 * time.Hour), Valid: true}

	newTicket := func(title string, deadline sql.NullTime) Ticket {
		t.Helper()
		ticket, err := queries.CreateTicket(ctx, CreateTicketParams{
			Title:       title,
			Description: "breached filter fixture",
			UserID:      owner.ID,
			Category:    "Hardware",
			Priority:    "High",
			SlaDeadline: deadline,
		})
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		return ticket
	}

	overdue := newTicket("overdue open", past)
	_ = newTicket("not yet due", future)
	_ = newTicket("no deadline", sql.NullTime{})

	paused := newTicket("overdue suspended", past)
	if _, err := queries.AssignTicket(ctx, AssignTicketParams{AssignedTo: assignee, ID: paused.ID}); err != nil {
		t.Fatalf("assign paused: %v", err)
	}
	if _, err := queries.SuspendTicket(ctx, SuspendTicketParams{ID: paused.ID, AssignedTo: assignee}); err != nil {
		t.Fatalf("suspend: %v", err)
	}

	closed := newTicket("overdue closed", past)
	if _, err := db.ExecContext(ctx, `UPDATE tickets SET status = 'Closed' WHERE id = $1`, closed.ID); err != nil {
		t.Fatalf("close: %v", err)
	}

	got, err := queries.GetAllTickets(ctx, GetAllTicketsParams{
		Limit:    50,
		Assigned: "any",
		Breached: true,
		Sort:     "newest",
	})
	if err != nil {
		t.Fatalf("GetAllTickets: %v", err)
	}
	if len(got) != 1 || got[0].ID != overdue.ID {
		t.Fatalf("breached list = %d tickets, want only overdue open", len(got))
	}
}
