package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

type UserLimitError struct {
	UserID uuid.UUID
	Role   string
	Limit  int32
	Active int64
}

func (e *UserLimitError) Error() string {
	return "target user has reached their maximum concurrent tickets limit"
}

func (cfg *apiConfig) checkUserLimit(ctx context.Context, user database.User) error {
	limit, err := cfg.DB.GetRoleLimitByRole(ctx, user.Role)
	if err != nil {
		return fmt.Errorf("couldn't fetch role limit: %w", err)
	}

	maxLimit := limit.MaxConcurrentTickets

	activeCount, err := cfg.DB.GetActiveTicketsCount(ctx, uuid.NullUUID{UUID: user.ID, Valid: true})
	if err != nil {
		return fmt.Errorf("couldn't fetch active tickets count: %w", err)
	}

	if activeCount >= int64(maxLimit) {
		return &UserLimitError{
			UserID: user.ID,
			Role:   user.Role,
			Limit:  maxLimit,
			Active: activeCount,
		}
	}

	return nil
}

func (cfg *apiConfig) respondUserLimit(w http.ResponseWriter, r *http.Request, err error, limitCode int) {
	var limitErr *UserLimitError
	if errors.As(err, &limitErr) {
		cfg.respondWithError(w, r, limitCode, err.Error(), err)
		return
	}
	cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't check user workload limit", err)
}
