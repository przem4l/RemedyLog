package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

// autoRouteError keeps the client-facing message of an auto-routing lookup
// failure next to the underlying error, so the handler can map it to HTTP.
type autoRouteError struct {
	msg string
	err error
}

func (e *autoRouteError) Error() string { return e.msg + ": " + e.err.Error() }

func (e *autoRouteError) Unwrap() error { return e.err }

// selectAutoAssignee picks the assignee for a new ticket: the client's VIP
// technician first, then the first matching routing rule in returned order
// (GetAllRoutingRules lists category+subcategory rules before category-only
// ones). A candidate who is not staff or is at cap is skipped.
// Workload checks here are unlocked pre-checks; the caller must re-check
// under LockUserForUpdate inside the create transaction.
func (cfg *apiConfig) selectAutoAssignee(ctx context.Context, q database.Querier, clientID uuid.UUID, category string, subcategory sql.NullString) (uuid.NullUUID, error) {
	vipRouting, err := q.GetVIPRoutingForClient(ctx, clientID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return uuid.NullUUID{}, &autoRouteError{msg: "Couldn't load VIP routing", err: err}
	}
	if err == nil {
		vipUser, errUser := q.GetUserById(ctx, vipRouting.TechnicianID)
		if errUser != nil && !errors.Is(errUser, sql.ErrNoRows) {
			return uuid.NullUUID{}, &autoRouteError{msg: "Couldn't load VIP technician", err: errUser}
		}
		// A VIP technician who is no longer staff is "no candidate", like one
		// at cap: fall through to the routing rules.
		if errUser == nil && isStaffRole(vipUser.Role) {
			if errLimit := cfg.checkUserLimit(ctx, q, vipUser); errLimit != nil {
				var limitErr *UserLimitError
				if !errors.As(errLimit, &limitErr) {
					return uuid.NullUUID{}, &autoRouteError{msg: "Couldn't check VIP technician workload", err: errLimit}
				}
			} else {
				return uuid.NullUUID{UUID: vipUser.ID, Valid: true}, nil
			}
		}
	}

	rules, err := q.GetAllRoutingRules(ctx)
	if err != nil {
		return uuid.NullUUID{}, &autoRouteError{msg: "Couldn't load routing rules", err: err}
	}
	for _, rule := range rules {
		if rule.Category != category {
			continue
		}
		if !rule.Subcategory.Valid || (subcategory.Valid && rule.Subcategory.String == subcategory.String) {
			targetUser, err := q.GetUserById(ctx, rule.AssignedTo)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					continue
				}
				return uuid.NullUUID{}, &autoRouteError{msg: "Couldn't load routing assignee", err: err}
			}
			if !isStaffRole(targetUser.Role) {
				continue
			}
			if errLimit := cfg.checkUserLimit(ctx, q, targetUser); errLimit != nil {
				var limitErr *UserLimitError
				if !errors.As(errLimit, &limitErr) {
					return uuid.NullUUID{}, &autoRouteError{msg: "Couldn't check routing assignee workload", err: errLimit}
				}
				continue
			}
			return uuid.NullUUID{UUID: rule.AssignedTo, Valid: true}, nil
		}
	}
	return uuid.NullUUID{}, nil
}

// respondAutoRouteError maps a selectAutoAssignee failure to a 500 with the
// same message the handler used before the extraction.
func (cfg *apiConfig) respondAutoRouteError(w http.ResponseWriter, r *http.Request, err error) {
	var routeErr *autoRouteError
	if errors.As(err, &routeErr) {
		cfg.respondWithError(w, r, http.StatusInternalServerError, routeErr.msg, routeErr.err)
		return
	}
	cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't route ticket", err)
}
