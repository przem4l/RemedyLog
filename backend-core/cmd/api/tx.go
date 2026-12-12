package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/przem4l/remedylog/internal/database"
)

// errTxUnavailable is returned by withTx when no transaction runner is
// configured. Callers must not fall back to autocommit: cap+assign relies on
// LockUserForUpdate holding its row lock until commit.
var errTxUnavailable = errors.New("transaction runner is not configured")

// txRunner runs fn inside one database transaction.
type txRunner func(ctx context.Context, fn func(database.Querier) error) error

// sqlTxRunner begins a transaction on db, runs fn with a Querier bound to it,
// and rolls back if fn fails or commits otherwise.
func sqlTxRunner(db *sql.DB) txRunner {
	return func(ctx context.Context, fn func(database.Querier) error) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		// Releases the transaction and its row locks if fn panics. After
		// Commit or the explicit Rollback below this is a no-op (sql.ErrTxDone).
		defer func() { _ = tx.Rollback() }()
		err = fn(database.New(tx))
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		return tx.Commit()
	}
}

// withTx runs fn in a transaction through cfg.runTx and fails closed when no
// runner is configured.
func (cfg *apiConfig) withTx(ctx context.Context, fn func(database.Querier) error) error {
	if cfg.runTx == nil {
		return errTxUnavailable
	}
	return cfg.runTx(ctx, fn)
}
