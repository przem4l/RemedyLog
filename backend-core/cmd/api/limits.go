package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) checkUserLimit(ctx context.Context, user database.User) error {
	limits, err := cfg.DB.GetAllRoleLimits(ctx)
	if err != nil {
		return fmt.Errorf("couldn't fetch role limits: %v", err)
	}

	var maxLimit int32 = 999
	for _, l := range limits {
		if l.RoleName == user.Role {
			maxLimit = l.MaxConcurrentTickets
			break
		}
	}

	activeCount, err := cfg.DB.GetActiveTicketsCount(ctx, uuid.NullUUID{UUID: user.ID, Valid: true})
	if err != nil {
		return fmt.Errorf("couldn't fetch active tickets count: %v", err)
	}

	if activeCount >= int64(maxLimit) {
		return errors.New("target user has reached their maximum concurrent tickets limit")
	}

	return nil
}
