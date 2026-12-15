package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"

	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
	"golang.org/x/crypto/bcrypt"
)

// bootstrapTxRunner is the transaction runner bootstrapAdmin uses in run.
// The advisory lock makes count and create atomic across replicas: a replica
// that starts at the same time waits, then counts the admin the first one
// created and skips.
func bootstrapTxRunner(db *sql.DB) txRunner {
	return advisoryLockedTx(db, advisoryLockBootstrapAdmin)
}

func bootstrapAdmin(ctx context.Context, runTx txRunner, email, password string, logger *slog.Logger) error {
	email = strings.TrimSpace(email)
	if email == "" && strings.TrimSpace(password) == "" {
		if logger != nil {
			logger.Info("bootstrap skipped: env unset")
		}
		return nil
	}
	if email == "" || password == "" {
		return fmt.Errorf("bootstrap admin: both BOOTSTRAP_ADMIN_EMAIL and BOOTSTRAP_ADMIN_PASSWORD are required")
	}

	var created bool
	var innerErr error
	err := runTx(ctx, func(db database.Querier) error {
		created, innerErr = bootstrapAdminTx(ctx, db, email, password, logger)
		return innerErr
	})
	if err != nil {
		if innerErr != nil {
			return err
		}
		return fmt.Errorf("bootstrap admin: %w", err)
	}
	if created && logger != nil {
		logger.Info("bootstrap admin created")
	}
	return nil
}

// bootstrapAdminTx creates the admin when the users table is empty. It runs
// inside the bootstrap transaction and reports whether it created the user.
func bootstrapAdminTx(ctx context.Context, db database.Querier, email, password string, logger *slog.Logger) (bool, error) {
	n, err := db.CountUsers(ctx)
	if err != nil {
		return false, fmt.Errorf("bootstrap admin: count users: %w", err)
	}
	if n > 0 {
		if logger != nil {
			logger.Info("bootstrap skipped: users exist")
		}
		return false, nil
	}

	email, err = normalizeEmail(email)
	if err != nil {
		return false, fmt.Errorf("bootstrap admin: %w", err)
	}
	if err := auth.ValidatePassword(password); err != nil {
		return false, fmt.Errorf("bootstrap admin: %w", err)
	}

	// bcrypt runs inside the locked transaction on purpose: this path runs
	// once, at startup, on an empty users table, so holding the advisory
	// lock for the hash (~70 ms) costs nothing. The rule to hash outside
	// locks is for the login hot path.
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), passwordHashCost)
	if err != nil {
		return false, fmt.Errorf("bootstrap admin: hash password: %w", err)
	}

	_, err = db.CreateUser(ctx, database.CreateUserParams{
		Email:          email,
		HashedPassword: string(hashed),
		Role:           "admin",
	})
	if err != nil {
		return false, fmt.Errorf("bootstrap admin: create user: %w", err)
	}
	return true, nil
}
