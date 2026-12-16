package database

import (
	"database/sql"
	"testing"

	_ "github.com/lib/pq"
)

// testPostgresImage matches the image docker-compose.yml and k8s run, so
// tests see the same pg_timezone_names as production.
const testPostgresImage = "postgres:15.18"

// openIntegrationDB returns a fresh database with the schema applied, in the
// package's shared Postgres container (pg_shared_test.go).
func openIntegrationDB(t *testing.T) (*sql.DB, *Queries) {
	t.Helper()
	db := openSharedPGDB(t, "")
	if err := db.Ping(); err != nil {
		t.Fatalf("Failed to ping db: %v", err)
	}
	return db, New(db)
}
