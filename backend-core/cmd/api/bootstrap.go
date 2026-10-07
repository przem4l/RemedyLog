package main

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
	"golang.org/x/crypto/bcrypt"
)

func bootstrapAdmin(ctx context.Context, db database.Querier, email, password string, logger *slog.Logger) error {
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

	n, err := db.CountUsers(ctx)
	if err != nil {
		return fmt.Errorf("bootstrap admin: count users: %w", err)
	}
	if n > 0 {
		if logger != nil {
			logger.Info("bootstrap skipped: users exist")
		}
		return nil
	}

	if !strings.Contains(email, "@") || !strings.Contains(email, ".") {
		return fmt.Errorf("bootstrap admin: invalid email format")
	}
	if err := auth.ValidatePassword(password); err != nil {
		return fmt.Errorf("bootstrap admin: %w", err)
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("bootstrap admin: hash password: %w", err)
	}

	_, err = db.CreateUser(ctx, database.CreateUserParams{
		Email:          email,
		HashedPassword: string(hashed),
		Role:           "admin",
	})
	if err != nil {
		return fmt.Errorf("bootstrap admin: create user: %w", err)
	}

	if logger != nil {
		logger.Info("bootstrap admin created")
	}
	return nil
}
