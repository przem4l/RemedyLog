package main

import (
	"context"
	"database/sql"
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

// errRoleLimitMissing means the user's role has no role_settings row. That
// is a configuration fault (500). It does not wrap sql.ErrNoRows, which
// assign handlers read as "ticket already assigned" or "ticket changed".
var errRoleLimitMissing = errors.New("role has no concurrent tickets limit configured")

func (cfg *apiConfig) checkUserLimit(ctx context.Context, q database.Querier, user database.User) error {
	limit, err := q.GetRoleLimitByRole(ctx, user.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("role %q: %w", user.Role, errRoleLimitMissing)
	}
	if err != nil {
		return fmt.Errorf("couldn't fetch role limit: %w", err)
	}

	maxLimit := limit.MaxConcurrentTickets

	activeCount, err := q.GetActiveTicketsCount(ctx, uuid.NullUUID{UUID: user.ID, Valid: true})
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

// errAssigneeNotStaff means the would-be assignee is not junior or above.
var errAssigneeNotStaff = errors.New("assignee must be a staff member")

// errLockedUserMissing means LockUserForUpdate found no user row. It does not
// wrap sql.ErrNoRows, so callers cannot confuse it with other missing rows
// such as role_settings.
var errLockedUserMissing = errors.New("user to lock does not exist")

// lockAndCheckUserLimit locks the user row and checks, against the locked row,
// that the user is staff and under the role cap. The locked row is the source
// of truth for the role, so a concurrent demotion cannot slip an assignment
// through.
func (cfg *apiConfig) lockAndCheckUserLimit(ctx context.Context, q database.Querier, user database.User) error {
	locked, err := q.LockUserForUpdate(ctx, user.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return errLockedUserMissing
	}
	if err != nil {
		return fmt.Errorf("couldn't lock user: %w", err)
	}
	if !isStaffRole(locked.Role) {
		return errAssigneeNotStaff
	}
	return cfg.checkUserLimit(ctx, q, locked)
}

// isAssignmentRefusal reports whether err means "this user cannot take the
// ticket now" (at cap or not staff) rather than a failure.
func isAssignmentRefusal(err error) bool {
	var limitErr *UserLimitError
	return errors.As(err, &limitErr) || errors.Is(err, errAssigneeNotStaff)
}

// respondUserLimit maps an assignment error: cap exceeded -> 409, assignee not
// staff -> 409 (the role changed after the request was validated), anything
// else -> 500 with fallback.
func (cfg *apiConfig) respondUserLimit(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	var limitErr *UserLimitError
	switch {
	case errors.As(err, &limitErr):
		cfg.respondWithError(w, r, http.StatusConflict, err.Error(), err)
	case errors.Is(err, errAssigneeNotStaff):
		cfg.respondWithError(w, r, http.StatusConflict, msgAssigneeNotStaff, err)
	default:
		cfg.respondWithError(w, r, http.StatusInternalServerError, fallback, err)
	}
}

const msgAssigneeNotStaff = "Assignee must be a staff member"
