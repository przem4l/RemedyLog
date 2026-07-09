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

	_ "github.com/lib/pq"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

func TestIntegrationDB(t *testing.T) {
	ctx := context.Background()

	postgresContainer, err := postgres.Run(ctx,
		"postgres:15-alpine",
		postgres.WithDatabase("testdb"),
		postgres.WithUsername("user"),
		postgres.WithPassword("password"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(5*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("Failed to start container: %v", err)
	}
	defer func() {
		if err := postgresContainer.Terminate(ctx); err != nil {
			t.Fatalf("Failed to terminate container: %v", err)
		}
	}()

	connStr, err := postgresContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("Failed to get connection string: %v", err)
	}

	db, err := sql.Open("postgres", connStr)
	if err != nil {
		t.Fatalf("Failed to connect to db: %v", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		t.Fatalf("Failed to ping db: %v", err)
	}

	// Load schema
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

	queries := New(db)

	// Integration Test
	user, err := queries.CreateUser(ctx, CreateUserParams{
		Email:          "integration@test.com",
		HashedPassword: "hash",
	})
	if err != nil {
		t.Fatalf("Failed to create user: %v", err)
	}

	if user.Email != "integration@test.com" {
		t.Errorf("Expected email integration@test.com, got %s", user.Email)
	}

	ticket, err := queries.CreateTicket(ctx, CreateTicketParams{
		Title:       "Integration Test Ticket",
		Description: "Should be saved in Postgres",
		UserID:      user.ID,
		Category:    "Software",
	})
	if err != nil {
		t.Fatalf("Failed to create ticket: %v", err)
	}

	if ticket.Title != "Integration Test Ticket" {
		t.Errorf("Expected ticket title Integration Test Ticket, got %s", ticket.Title)
	}

	t.Log("Integration test passed successfully!")
}
