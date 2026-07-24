package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) checkUserLimit(ctx context.Context, user database.User) error {
	limit, err := cfg.DB.GetRoleLimitByRole(ctx, user.Role)
	if err != nil {
		limit = database.RoleSetting{
			MaxConcurrentTickets: 999,
		}
	}

	maxLimit := limit.MaxConcurrentTickets

	activeCount, err := cfg.DB.GetActiveTicketsCount(ctx, uuid.NullUUID{UUID: user.ID, Valid: true})
	if err != nil {
		return fmt.Errorf("couldn't fetch active tickets count: %w", err)
	}

	if activeCount >= int64(maxLimit) {
		return errors.New("target user has reached their maximum concurrent tickets limit")
	}

	return nil
}
