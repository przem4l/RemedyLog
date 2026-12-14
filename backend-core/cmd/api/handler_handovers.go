package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerHandoversCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	type parameters struct {
		ToUser uuid.UUID `json:"to_user"`
		Reason string    `json:"reason"`
	}

	ticket, ok := cfg.loadVisibleTicket(w, r, ctx, user, ticketID)
	if !ok {
		return
	}
	if !isAssignee(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You do not own this ticket", nil)
		return
	}
	if ticket.IsSuspended {
		cfg.respondWithError(w, r, http.StatusConflict, "Resume the ticket before requesting a handover", nil)
		return
	}
	if ticket.DeletedAt.Valid {
		cfg.respondWithError(w, r, http.StatusConflict, "Restore the ticket from trash first", nil)
		return
	}
	if isTerminalTicketStatus(ticket.Status) {
		cfg.respondWithError(w, r, http.StatusConflict, "Cannot handover a closed or resolved ticket", nil)
		return
	}

	// The body is read after the 404/403/409 checks, so a caller who cannot
	// see the ticket gets 404 whatever the body holds.
	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}
	if params.ToUser == uuid.Nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, "to_user is required", nil)
		return
	}
	if params.ToUser == user.ID {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Cannot hand over a ticket to yourself", nil)
		return
	}
	reason, err := handoverReasonField.validate(params.Reason, false)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), err)
		return
	}

	targetUser, err := cfg.DB.GetUserById(ctx, params.ToUser)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Target user not found", err)
		return
	}
	if !isStaffRole(targetUser.Role) {
		cfg.respondWithError(w, r, http.StatusBadRequest, msgAssigneeNotStaff, nil)
		return
	}

	if err := cfg.checkUserLimit(ctx, cfg.DB, targetUser); err != nil {
		cfg.respondUserLimit(w, r, err, "Couldn't check user workload limit")
		return
	}

	var dbReason sql.NullString
	if reason != "" {
		dbReason = sql.NullString{String: reason, Valid: true}
	}

	handover, err := cfg.DB.CreateHandover(ctx, database.CreateHandoverParams{
		ID:       uuid.New(),
		TicketID: ticketID,
		FromUser: user.ID,
		ToUser:   targetUser.ID,
		Reason:   dbReason,
	})
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == pqUniqueViolation {
			cfg.respondWithError(w, r, http.StatusConflict, "A pending handover already exists for this ticket", err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't create handover request", err)
		return
	}

	cfg.audit(ctx, ticketID, user.ID, "TICKET_HANDOVER_REQUESTED")
	cfg.respondWithJSON(w, http.StatusCreated, databaseHandoverToHandover(handover))
}

func (cfg *apiConfig) handlerHandoversPending(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	handovers, err := cfg.DB.GetPendingHandoversForUser(ctx, user.ID)

	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch handovers", err)
		return
	}
	cfg.respondWithJSON(w, http.StatusOK, databaseHandoversToHandovers(handovers))
}

func (cfg *apiConfig) handlerHandoversRespond(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	handoverID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid handover ID")
	if !ok {
		return
	}

	type parameters struct {
		Status string `json:"status"`
	}
	handover, err := cfg.DB.GetHandover(ctx, handoverID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Handover not found", err)
		return
	}
	// A handover addressed to someone else is answered exactly like a
	// missing one; only its addressee learns that it is no longer pending.
	if handover.ToUser != user.ID {
		cfg.respondWithError(w, r, http.StatusNotFound, "Handover not found", sql.ErrNoRows)
		return
	}
	if handover.Status != handoverStatusPending {
		cfg.respondWithError(w, r, http.StatusConflict, errHandoverNotPending.Error(), errHandoverNotPending)
		return
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	var updatedHandover database.TicketHandover

	switch params.Status {
	case handoverStatusAccepted:
		var void error
		err := cfg.withTx(ctx, func(q database.Querier) error {
			setStatus := func(status string) (database.TicketHandover, error) {
				return q.UpdateHandoverStatus(ctx, database.UpdateHandoverStatusParams{ID: handoverID, Status: status})
			}
			var txErr error
			updatedHandover, void, txErr = cfg.settleHandoverTx(ctx, q, handover, user.ID, handoverStatusAccepted, setStatus)
			return txErr
		})
		if err != nil {
			cfg.respondHandoverTxError(w, r, err, "Couldn't accept handover")
			return
		}
		if void != nil {
			cfg.audit(ctx, handover.TicketID, user.ID, "HANDOVER_CANCELLED")
			cfg.respondHandoverVoid(w, r, void)
			return
		}

		cfg.audit(ctx, handover.TicketID, user.ID, "TICKET_HANDOVER_ACCEPTED")
		cfg.notifyAssignedID(ctx, handover.TicketID, user.ID, user.ID)
	case handoverStatusRejected:
		updatedHandover, err = cfg.DB.UpdateHandoverStatus(ctx, database.UpdateHandoverStatusParams{
			ID:     handoverID,
			Status: handoverStatusRejected,
		})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				cfg.respondHandoverTxError(w, r, errHandoverNotPending, "Couldn't update handover status")
				return
			}
			cfg.respondHandoverTxError(w, r, err, "Couldn't update handover status")
			return
		}

		cfg.audit(ctx, handover.TicketID, user.ID, "TICKET_HANDOVER_REJECTED")
	default:
		cfg.respondWithError(w, r, http.StatusBadRequest, "Status must be Accepted or Rejected", nil)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseHandoverToHandover(updatedHandover))
}

func (cfg *apiConfig) handlerHandoversGetAllPending(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	handovers, err := cfg.DB.GetAllPendingHandovers(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch pending handovers", err)
		return
	}
	cfg.respondWithJSON(w, http.StatusOK, databaseHandoversToHandovers(handovers))
}

func (cfg *apiConfig) handlerHandoversAdminResolve(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	handoverID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid handover ID")
	if !ok {
		return
	}

	type parameters struct {
		Action       string     `json:"action"`
		TargetUserID *uuid.UUID `json:"target_user_id,omitempty"`
	}

	handover, err := cfg.DB.GetHandover(ctx, handoverID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Handover not found", err)
		return
	}
	if handover.Status != handoverStatusPending {
		cfg.respondWithError(w, r, http.StatusConflict, errHandoverNotPending.Error(), nil)
		return
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	var updatedHandover database.TicketHandover

	switch params.Action {
	case "cancel":
		updatedHandover, err = cfg.DB.UpdateHandoverStatusAdmin(ctx, database.UpdateHandoverStatusAdminParams{
			Status: handoverStatusCancelled,
			ID:     handoverID,
		})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				cfg.respondHandoverTxError(w, r, errHandoverNotPending, "Couldn't cancel handover")
				return
			}
			cfg.respondHandoverTxError(w, r, err, "Couldn't cancel handover")
			return
		}

		cfg.audit(ctx, handover.TicketID, user.ID, "HANDOVER_ADMIN_CANCELLED")
		cfg.respondWithJSON(w, http.StatusOK, databaseHandoverToHandover(updatedHandover))

	case "accept":
		var void error
		err := cfg.withTx(ctx, func(q database.Querier) error {
			var txErr error
			updatedHandover, void, txErr = cfg.settleHandoverTx(ctx, q, handover, handover.ToUser, handoverStatusAccepted, adminSetHandoverStatus(ctx, q, handoverID))
			return txErr
		})
		if err != nil {
			cfg.respondHandoverTxError(w, r, err, "Couldn't accept handover")
			return
		}
		if void != nil {
			cfg.audit(ctx, handover.TicketID, user.ID, "HANDOVER_CANCELLED")
			cfg.respondHandoverVoid(w, r, void)
			return
		}

		cfg.audit(ctx, handover.TicketID, user.ID, "HANDOVER_ADMIN_ACCEPTED")
		cfg.notifyAssignedID(ctx, handover.TicketID, handover.ToUser, user.ID)
		cfg.respondWithJSON(w, http.StatusOK, databaseHandoverToHandover(updatedHandover))

	case "reassign":
		if params.TargetUserID == nil || *params.TargetUserID == uuid.Nil {
			cfg.respondWithError(w, r, http.StatusBadRequest, "target_user_id is required for reassign", nil)
			return
		}

		target, err := cfg.DB.GetUserById(ctx, *params.TargetUserID)
		if err != nil {
			cfg.respondNotFoundOrInternal(w, r, errUserNotFound.Error(), err)
			return
		}
		if !isStaffRole(target.Role) {
			cfg.respondWithError(w, r, http.StatusBadRequest, msgAssigneeNotStaff, nil)
			return
		}

		var void error
		err = cfg.withTx(ctx, func(q database.Querier) error {
			var txErr error
			updatedHandover, void, txErr = cfg.settleHandoverTx(ctx, q, handover, target.ID, handoverStatusCancelled, adminSetHandoverStatus(ctx, q, handoverID))
			return txErr
		})
		if err != nil {
			cfg.respondHandoverTxError(w, r, err, "Couldn't reassign handover")
			return
		}
		if void != nil {
			cfg.audit(ctx, handover.TicketID, user.ID, "HANDOVER_CANCELLED")
			cfg.respondHandoverVoid(w, r, void)
			return
		}

		cfg.audit(ctx, handover.TicketID, user.ID, "HANDOVER_ADMIN_REASSIGNED")
		cfg.notifyAssignedID(ctx, handover.TicketID, *params.TargetUserID, user.ID)
		cfg.respondWithJSON(w, http.StatusOK, databaseHandoverToHandover(updatedHandover))

	default:
		cfg.respondWithError(w, r, http.StatusBadRequest, "Invalid action. Must be 'accept', 'cancel', or 'reassign'", nil)
	}
}

var (
	errHandoverAssignmentChanged = errors.New("ticket is no longer assigned to the handover sender")
	errHandoverNotPending        = errors.New("handover is not pending")
	errHandoverTicketTerminal    = errors.New("ticket is already resolved or closed")
	errUserNotFound              = errors.New("user not found")
)

// isHandoverVoid reports whether transferring h to assignee failed in a way
// that means h can never complete: the ticket is resolved or closed, or h's
// own target is not staff. Such a handover is cancelled rather than left
// Pending. A non-staff ad-hoc reassign target does not void h; that request
// just fails.
func isHandoverVoid(err error, h database.TicketHandover, assignee uuid.UUID) bool {
	if errors.Is(err, errHandoverTicketTerminal) {
		return true
	}
	return errors.Is(err, errAssigneeNotStaff) && assignee == h.ToUser
}

func adminSetHandoverStatus(ctx context.Context, q database.Querier, handoverID uuid.UUID) func(string) (database.TicketHandover, error) {
	return func(status string) (database.TicketHandover, error) {
		return q.UpdateHandoverStatusAdmin(ctx, database.UpdateHandoverStatusAdminParams{ID: handoverID, Status: status})
	}
}

// settleHandoverTx runs inside a transaction. It transfers the ticket to
// assignee and then moves the Pending handover to finalStatus with setStatus
// (a compare-and-set on Pending). If the transfer can never happen (see
// isHandoverVoid), it cancels the handover instead and returns the reason as
// void with a nil error, so the caller commits the cancellation and answers
// 409. Any other error rolls the transaction back.
func (cfg *apiConfig) settleHandoverTx(ctx context.Context, q database.Querier, h database.TicketHandover, assignee uuid.UUID, finalStatus string, setStatus func(string) (database.TicketHandover, error)) (database.TicketHandover, error, error) {
	transferErr := cfg.forceAssignHandoverTicket(ctx, q, h.TicketID, h.FromUser, assignee)
	if transferErr != nil && !isHandoverVoid(transferErr, h, assignee) {
		return database.TicketHandover{}, nil, transferErr
	}
	status := finalStatus
	if transferErr != nil {
		status = handoverStatusCancelled
	}
	updated, err := setStatus(status)
	if errors.Is(err, sql.ErrNoRows) {
		return database.TicketHandover{}, nil, errHandoverNotPending
	}
	if err != nil {
		return database.TicketHandover{}, nil, err
	}
	return updated, transferErr, nil
}

func (cfg *apiConfig) respondHandoverVoid(w http.ResponseWriter, r *http.Request, void error) {
	msg := "Ticket is already resolved or closed. The handover was cancelled."
	if errors.Is(void, errAssigneeNotStaff) {
		msg = msgAssigneeNotStaff + ". The handover was cancelled."
	}
	cfg.respondWithError(w, r, http.StatusConflict, msg, void)
}

// forceAssignHandoverTicket moves the ticket from fromUser to assignee inside
// the caller's transaction, under the assignee's row lock.
func (cfg *apiConfig) forceAssignHandoverTicket(ctx context.Context, q database.Querier, ticketID, fromUser, assignee uuid.UUID) error {
	// Early terminal check, so a resolved ticket voids the handover even when
	// the assignee is at cap.
	early, err := q.GetTicketById(ctx, ticketID)
	if errors.Is(err, sql.ErrNoRows) {
		// Hard-deleted after the handover row was read (the delete
		// cascades to the handover): the sender no longer holds it.
		return errHandoverAssignmentChanged
	}
	if err != nil {
		return err
	}
	if isTerminalTicketStatus(early.Status) {
		return errHandoverTicketTerminal
	}
	// The role comes from the locked row; a missing row is errLockedUserMissing.
	if err := cfg.lockAndCheckUserLimit(ctx, q, database.User{ID: assignee}); err != nil {
		return err
	}
	// Read again after the lock: the request may have waited on it while the
	// ticket was suspended or resumed. The deadline comes from this row, and
	// the transfer only applies if suspended_at and sla_deadline still hold
	// the values read here.
	ticket, err := q.GetTicketById(ctx, ticketID)
	if errors.Is(err, sql.ErrNoRows) {
		return errHandoverAssignmentChanged
	}
	if err != nil {
		return err
	}
	if isTerminalTicketStatus(ticket.Status) {
		return errHandoverTicketTerminal
	}
	newDeadline, err := cfg.deadlineAfterSuspend(ctx, ticket, time.Now())
	if err != nil {
		return err
	}
	_, err = q.TransferAssignedTicket(ctx, database.TransferAssignedTicketParams{
		AssignedTo:          uuid.NullUUID{UUID: assignee, Valid: true},
		ID:                  ticketID,
		SlaDeadline:         newDeadline,
		FromUser:            uuid.NullUUID{UUID: fromUser, Valid: true},
		ExpectedSuspendedAt: ticket.SuspendedAt,
		ExpectedSlaDeadline: ticket.SlaDeadline,
	})
	if errors.Is(err, sql.ErrNoRows) {
		// Tell apart the guards that can fire after the read above.
		current, getErr := q.GetTicketById(ctx, ticketID)
		switch {
		case errors.Is(getErr, sql.ErrNoRows):
			return errHandoverAssignmentChanged
		case getErr != nil:
			return fmt.Errorf("couldn't re-read ticket after transfer miss: %w", getErr)
		case isTerminalTicketStatus(current.Status):
			return errHandoverTicketTerminal
		case current.DeletedAt.Valid || !current.AssignedTo.Valid || current.AssignedTo.UUID != fromUser:
			return errHandoverAssignmentChanged
		default:
			return errTicketChanged
		}
	}
	return err
}

func (cfg *apiConfig) respondHandoverTxError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	var limitErr *UserLimitError
	if errors.As(err, &limitErr) {
		cfg.respondWithError(w, r, http.StatusConflict, err.Error(), err)
		return
	}
	if errors.Is(err, errLockedUserMissing) {
		cfg.respondWithError(w, r, http.StatusNotFound, errUserNotFound.Error(), err)
		return
	}
	if errors.Is(err, errHandoverAssignmentChanged) {
		cfg.respondWithError(w, r, http.StatusConflict, "Ticket is no longer assigned to the handover sender", err)
		return
	}
	if errors.Is(err, errHandoverNotPending) {
		cfg.respondWithError(w, r, http.StatusConflict, errHandoverNotPending.Error(), err)
		return
	}
	if errors.Is(err, errAssigneeNotStaff) {
		cfg.respondWithError(w, r, http.StatusConflict, msgAssigneeNotStaff, err)
		return
	}
	if errors.Is(err, errTicketChanged) {
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketChanged, err)
		return
	}
	cfg.respondWithError(w, r, http.StatusInternalServerError, fallback, err)
}
