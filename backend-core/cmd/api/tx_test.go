package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/przem4l/remedylog/internal/database"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

// passthroughTx runs fn directly against q. Unit tests with a mocked Querier
// use it where production code opens a transaction.
func passthroughTx(q database.Querier) txRunner {
	return func(_ context.Context, fn func(database.Querier) error) error {
		return fn(q)
	}
}

func TestWithTxFailsClosed(t *testing.T) {
	cfg := &apiConfig{}
	called := false
	err := cfg.withTx(context.Background(), func(database.Querier) error {
		called = true
		return nil
	})
	if !errors.Is(err, errTxUnavailable) {
		t.Fatalf("withTx error = %v, want errTxUnavailable", err)
	}
	if called {
		t.Fatal("withTx called fn without a transaction runner")
	}
}

// testPostgresImage is the Postgres image docker-compose.yml and
// k8s/base/db-statefulset.yaml run. The Debian image ships its own tzdata, so
// pg_timezone_names matches production (no US/Eastern, no CET); the
// Alpine variant knows the legacy links and would hide zone mismatches.
const testPostgresImage = "postgres:15.18"

// openTxTestDB starts a throwaway Postgres with the schema applied.
func openTxTestDB(t *testing.T) *sql.DB {
	t.Helper()
	return openTxTestDBThrough(t, "")
}

// openTxTestDBThrough is openTxTestDB that applies only the migrations whose
// file name sorts at or before last ("" applies all of them).
func openTxTestDBThrough(t *testing.T, last string) *sql.DB {
	t.Helper()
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
		t.Fatalf("start container: %v", err)
	}
	t.Cleanup(func() {
		if err := container.Terminate(context.Background()); err != nil {
			t.Errorf("terminate container: %v", err)
		}
	})
	connStr, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	db, err := sql.Open("postgres", connStr)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	err = filepath.WalkDir("../../sql/schema", func(path string, d fs.DirEntry, err error) error {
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
	if err != nil {
		t.Fatalf("migrations: %v", err)
	}
	return db
}

func TestSQLTxRunner(t *testing.T) {
	db := openTxTestDB(t)
	run := sqlTxRunner(db)
	ctx := context.Background()
	queries := database.New(db)

	t.Run("commits on success", func(t *testing.T) {
		err := run(ctx, func(q database.Querier) error {
			_, err := q.CreateUser(ctx, database.CreateUserParams{Email: "commit@test.com", HashedPassword: "x", Role: "junior"})
			return err
		})
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		if _, err := queries.GetUserByEmail(ctx, "commit@test.com"); err != nil {
			t.Fatalf("committed user not visible: %v", err)
		}
	})

	t.Run("rolls back on error", func(t *testing.T) {
		boom := errors.New("boom")
		err := run(ctx, func(q database.Querier) error {
			if _, err := q.CreateUser(ctx, database.CreateUserParams{Email: "rollback@test.com", HashedPassword: "x", Role: "junior"}); err != nil {
				return err
			}
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("run error = %v, want %v", err, boom)
		}
		if _, err := queries.GetUserByEmail(ctx, "rollback@test.com"); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("rolled back user lookup error = %v, want sql.ErrNoRows", err)
		}
	})

	t.Run("rolls back on panic", func(t *testing.T) {
		const email = "panic@test.com"
		func() {
			defer func() {
				if r := recover(); r == nil {
					t.Fatal("run did not propagate the panic from fn")
				}
			}()
			_ = run(ctx, func(q database.Querier) error {
				if _, err := q.CreateUser(ctx, database.CreateUserParams{Email: email, HashedPassword: "x", Role: "junior"}); err != nil {
					t.Fatalf("create user: %v", err)
				}
				panic("boom")
			})
		}()

		// A leaked transaction would keep its uncommitted row and unique-index
		// entry, so inserting the same email again would block on it. The
		// timeout turns that hang into a failure.
		bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		errProbe := errors.New("probe")
		err := run(bounded, func(q database.Querier) error {
			if _, err := q.CreateUser(bounded, database.CreateUserParams{Email: email, HashedPassword: "x", Role: "junior"}); err != nil {
				return err
			}
			return errProbe
		})
		if !errors.Is(err, errProbe) {
			t.Fatalf("follow-up run error = %v, want %v (panicking transaction still open?)", err, errProbe)
		}
		if _, err := queries.GetUserByEmail(ctx, email); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("panicked user lookup error = %v, want sql.ErrNoRows", err)
		}
	})

	t.Run("returns BeginTx error without calling fn", func(t *testing.T) {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		called := false
		err := run(cancelled, func(database.Querier) error {
			called = true
			return nil
		})
		if err == nil {
			t.Fatal("run with cancelled context returned nil")
		}
		if called {
			t.Fatal("fn called after BeginTx failed")
		}
	})
}
