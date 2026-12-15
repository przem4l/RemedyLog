package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"time"

	"github.com/przem4l/remedylog/internal/database"
)

// Postgres advisory lock keys. Every API replica uses the same keys, so a
// lock taken by one replica is seen by all of them.
const (
	advisoryLockTrashPurge     int64 = 7_243_001
	advisoryLockBootstrapAdmin int64 = 7_243_002
)

// tryAdvisoryLock takes the session advisory lock key on a connection
// reserved from db, without waiting. When acquired is true the caller must
// call unlock, which releases the lock and returns the connection to the
// pool. A session lock (not a transaction lock) lets the holder run many
// short transactions and non-database work while it holds the lock.
func tryAdvisoryLock(ctx context.Context, db *sql.DB, key int64) (unlock func(), acquired bool, err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, false, err
	}
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&acquired); err != nil {
		// The lock may have been taken before the error; dropping the
		// session releases it.
		discardConn(conn)
		return nil, false, err
	}
	if !acquired {
		_ = conn.Close()
		return nil, false, nil
	}
	return func() {
		// ctx may already be cancelled (shutdown); unlock with its own deadline.
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var released bool
		if err := conn.QueryRowContext(unlockCtx, `SELECT pg_advisory_unlock($1)`, key).Scan(&released); err != nil || !released {
			discardConn(conn)
			return
		}
		_ = conn.Close()
	}, true, nil
}

// discardConn closes conn's database session instead of returning it to the
// pool, which releases every session advisory lock it holds.
func discardConn(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	_ = conn.Close()
}

// advisoryLockedTx is sqlTxRunner that first takes the transaction advisory
// lock key, waiting for it. Runs with the same key serialize across all
// replicas; the lock is released at commit or rollback.
func advisoryLockedTx(db *sql.DB, key int64) txRunner {
	return func(ctx context.Context, fn func(database.Querier) error) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, key); err != nil {
			return err
		}
		if err := fn(database.New(tx)); err != nil {
			return err
		}
		return tx.Commit()
	}
}
