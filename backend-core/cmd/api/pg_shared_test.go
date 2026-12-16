package main

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

// The package shares one Postgres container. It starts on the first call to
// openTxTestDB (tests that never touch Postgres do not need Docker) and is
// terminated by TestMain. Every test still gets its own database, copied
// from a template that already has the migrations applied, so tests see an
// empty migrated schema and cannot observe each other's rows, sessions, or
// advisory locks (Postgres scopes advisory locks to the database).

// TestMain runs the package tests and then stops the shared container.
func TestMain(m *testing.M) {
	keepRyukForRun()
	code := m.Run()
	stopSharedPG()
	os.Exit(code)
}

// keepRyukForRun makes Ryuk wait 10 minutes (the default go test -timeout)
// after its last client leaves before it removes the session's containers.
// The default is 10 seconds. go test ./... runs this package and
// internal/database at the same time, and both join one Ryuk. Through at
// least v0.45.0, testcontainers-go treats a Ryuk connection as made before
// Ryuk acknowledges it, so a package that joins while Ryuk is still starting
// can end up with no connection. Ryuk then removed this package's Postgres
// 10 seconds after internal/database finished, in the middle of the run.
// internal/database/pg_shared_test.go does the same. An explicit
// RYUK_RECONNECTION_TIMEOUT wins.
func keepRyukForRun() {
	if os.Getenv("RYUK_RECONNECTION_TIMEOUT") != "" || os.Getenv("TESTCONTAINERS_RYUK_RECONNECTION_TIMEOUT") != "" {
		return
	}
	_ = os.Setenv("TESTCONTAINERS_RYUK_RECONNECTION_TIMEOUT", "10m")
}

// pgCluster is the shared container plus the bookkeeping for the databases
// created in it.
type pgCluster struct {
	container *postgres.PostgresContainer
	dsn       url.URL // the container's default database
	admin     *sql.DB // runs CREATE DATABASE / DROP DATABASE

	mu        sync.Mutex        // serializes CREATE DATABASE and template builds
	templates map[string]string // last migration ("" = all) -> template database
	seq       int               // suffix for the next database name
}

var (
	sharedPGOnce sync.Once
	sharedPG     *pgCluster
	sharedPGErr  error
)

func sharedPGCluster() (*pgCluster, error) {
	sharedPGOnce.Do(func() { sharedPG, sharedPGErr = startPGCluster() })
	return sharedPG, sharedPGErr
}

func startPGCluster() (*pgCluster, error) {
	ctx := context.Background()
	container, err := postgres.Run(ctx,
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
		if container != nil {
			_ = container.Terminate(ctx)
		}
		return nil, fmt.Errorf("start container: %w", err)
	}
	connStr, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		_ = container.Terminate(ctx)
		return nil, fmt.Errorf("connection string: %w", err)
	}
	u, err := url.Parse(connStr)
	if err != nil {
		_ = container.Terminate(ctx)
		return nil, fmt.Errorf("parse connection string: %w", err)
	}
	admin, err := sql.Open("postgres", connStr)
	if err != nil {
		_ = container.Terminate(ctx)
		return nil, fmt.Errorf("open admin db: %w", err)
	}
	return &pgCluster{container: container, dsn: *u, admin: admin, templates: map[string]string{}}, nil
}

func stopSharedPG() {
	if sharedPG == nil {
		return
	}
	_ = sharedPG.admin.Close()
	if err := sharedPG.container.Terminate(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "terminate container: %v\n", err)
	}
}

func (c *pgCluster) dsnFor(name string) string {
	u := c.dsn
	u.Path = "/" + name
	return u.String()
}

// nextNameLocked returns an unused database name. Callers hold c.mu.
func (c *pgCluster) nextNameLocked(prefix string) string {
	c.seq++
	return fmt.Sprintf("%s_%d", prefix, c.seq)
}

// templateLocked returns the template database with the migrations through
// last applied, building it on first use. Callers hold c.mu.
func (c *pgCluster) templateLocked(last string) (string, error) {
	if name, ok := c.templates[last]; ok {
		return name, nil
	}
	name := c.nextNameLocked("template")
	if _, err := c.admin.Exec("CREATE DATABASE " + name); err != nil {
		return "", fmt.Errorf("create %s: %w", name, err)
	}
	db, err := sql.Open("postgres", c.dsnFor(name))
	if err != nil {
		return "", fmt.Errorf("open %s: %w", name, err)
	}
	err = applyTestMigrations(db, last)
	// CREATE DATABASE ... TEMPLATE refuses a template with open sessions.
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", fmt.Errorf("migrations: %w", err)
	}
	c.templates[last] = name
	return name, nil
}

// applyTestMigrations runs the goose Up sections of sql/schema in file name
// order, stopping after last ("" applies all of them).
func applyTestMigrations(db *sql.DB, last string) error {
	return filepath.WalkDir("../../sql/schema", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".sql") {
			return err
		}
		if last != "" && d.Name() > last {
			return nil
		}
		content, err := os.ReadFile(path) // #nosec G304 -- fixed schema directory in tests
		if err != nil {
			return err
		}
		up := strings.Split(string(content), "-- +goose Down")[0]
		if _, err := db.Exec(up); err != nil {
			return fmt.Errorf("apply %s: %w", path, err)
		}
		return nil
	})
}

// openSharedPGDB creates a fresh database for t in the shared container,
// copied from the template for last, and drops it when t ends.
func openSharedPGDB(t *testing.T, last string) *sql.DB {
	t.Helper()
	c, err := sharedPGCluster()
	if err != nil {
		t.Fatalf("%v", err)
	}
	c.mu.Lock()
	tmpl, err := c.templateLocked(last)
	var name string
	if err == nil {
		name = c.nextNameLocked("test")
		_, err = c.admin.Exec("CREATE DATABASE " + name + " TEMPLATE " + tmpl)
	}
	c.mu.Unlock()
	if err != nil {
		t.Fatalf("create test database: %v", err)
	}
	db, err := sql.Open("postgres", c.dsnFor(name))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
		// FORCE ends sessions a test left behind (for example a goroutine
		// still holding a connection).
		if _, err := c.admin.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)"); err != nil {
			t.Errorf("drop database %s: %v", name, err)
		}
	})
	return db
}
