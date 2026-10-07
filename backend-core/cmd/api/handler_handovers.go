package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/przem4l/remedylog/internal/database"
)

type txBeginner interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

func (cfg *apiConfig) withTx(ctx context.Context, fn func(database.Querier) error) error {
	beginner, ok := cfg.sqlDB.(txBeginner)
	if !ok {
		return fn(cfg.DB)
	}
	tx, err := beginner.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	err = fn(database.New(tx))
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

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

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	ticket, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Ticket not found", err)
		return
	}
	if !ticket.AssignedTo.Valid || ticket.AssignedTo.UUID != user.ID {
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

	targetUser, err := cfg.DB.GetUserById(ctx, params.ToUser)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Target user not found", err)
		return
	}

	if err := cfg.checkUserLimit(ctx, cfg.DB, targetUser); err != nil {
		cfg.respondUserLimit(w, r, err, http.StatusBadRequest, "Couldn't check user workload limit")
		return
	}

	var dbReason sql.NullString
	if params.Reason != "" {
		dbReason = sql.NullString{String: params.Reason, Valid: true}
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
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			cfg.respondWithError(w, r, http.StatusConflict, "A pending handover already exists for this ticket", err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't create handover request", err)
		return
	}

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
	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	handover, err := cfg.DB.GetHandover(ctx, handoverID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Handover not found", err)
		return
	}
	if handover.ToUser != user.ID || handover.Status != "Pending" {
		cfg.respondWithError(w, r, http.StatusForbidden, "Cannot respond to this handover", nil)
		return
	}

	var updatedHandover database.TicketHandover

	switch params.Status {
	case "Accepted":
		err := cfg.withTx(ctx, func(q database.Querier) error {
			var txErr error
			updatedHandover, txErr = q.UpdateHandoverStatus(ctx, database.UpdateHandoverStatusParams{
				ID:     handoverID,
				Status: "Accepted",
			})
			if errors.Is(txErr, sql.ErrNoRows) {
				return errHandoverNotPending
			}
			if txErr != nil {
				return txErr
			}
			return cfg.forceAssignHandoverTicket(ctx, q, handover.TicketID, handover.FromUser, user.ID)
		})
		if err != nil {
			cfg.respondHandoverTxError(w, r, err, "Couldn't accept handover")
			return
		}

		cfg.audit(ctx, handover.TicketID, user.ID, "TICKET_HANDOVER_ACCEPTED")
		cfg.notifyAssignedID(ctx, handover.TicketID, user.ID, user.ID)
	case "Rejected":
		updatedHandover, err = cfg.DB.UpdateHandoverStatus(ctx, database.UpdateHandoverStatusParams{
			ID:     handoverID,
			Status: "Rejected",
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

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	handover, err := cfg.DB.GetHandover(ctx, handoverID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Handover not found", err)
		return
	}
	if handover.Status != "Pending" {
		cfg.respondWithError(w, r, http.StatusConflict, errHandoverNotPending.Error(), nil)
		return
	}

	var updatedHandover database.TicketHandover

	switch params.Action {
	case "cancel":
		updatedHandover, err = cfg.DB.UpdateHandoverStatusAdmin(ctx, database.UpdateHandoverStatusAdminParams{
			Status: "Cancelled",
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
		err := cfg.withTx(ctx, func(q database.Querier) error {
			var txErr error
			updatedHandover, txErr = q.UpdateHandoverStatusAdmin(ctx, database.UpdateHandoverStatusAdminParams{
				Status: "Accepted",
				ID:     handoverID,
			})
			if errors.Is(txErr, sql.ErrNoRows) {
				return errHandoverNotPending
			}
			if txErr != nil {
				return txErr
			}
			return cfg.forceAssignHandoverTicket(ctx, q, handover.TicketID, handover.FromUser, handover.ToUser)
		})
		if err != nil {
			cfg.respondHandoverTxError(w, r, err, "Couldn't accept handover")
			return
		}

		cfg.audit(ctx, handover.TicketID, user.ID, "HANDOVER_ADMIN_ACCEPTED")
		cfg.notifyAssignedID(ctx, handover.TicketID, handover.ToUser, user.ID)
		cfg.respondWithJSON(w, http.StatusOK, databaseHandoverToHandover(updatedHandover))

	case "reassign":
		if params.TargetUserID == nil {
			cfg.respondWithError(w, r, http.StatusBadRequest, "Target user ID is required for reassign", nil)
			return
		}

		err := cfg.withTx(ctx, func(q database.Querier) error {
			var txErr error
			updatedHandover, txErr = q.UpdateHandoverStatusAdmin(ctx, database.UpdateHandoverStatusAdminParams{
				Status: "Cancelled",
				ID:     handoverID,
			})
			if errors.Is(txErr, sql.ErrNoRows) {
				return errHandoverNotPending
			}
			if txErr != nil {
				return txErr
			}
			return cfg.forceAssignHandoverTicket(ctx, q, handover.TicketID, handover.FromUser, *params.TargetUserID)
		})
		if err != nil {
			cfg.respondHandoverTxError(w, r, err, "Couldn't reassign handover")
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
	errUserNotFound              = errors.New("user not found")
)

func isTerminalTicketStatus(status string) bool {
	switch status {
	case "Solved", "Client Approved", "Closed":
		return true
	default:
		return false
	}
}

func (cfg *apiConfig) forceAssignHandoverTicket(ctx context.Context, q database.Querier, ticketID, fromUser, assignee uuid.UUID) error {
	assigneeUser, err := q.GetUserById(ctx, assignee)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errUserNotFound
		}
		return err
	}
	if err := cfg.lockAndCheckUserLimit(ctx, q, assigneeUser); err != nil {
		return err
	}
	newDeadline, err := cfg.extendSLAIfSuspended(ctx, q, ticketID, time.Now())
	if err != nil {
		return err
	}
	_, err = q.TransferAssignedTicket(ctx, database.TransferAssignedTicketParams{
		AssignedTo:  uuid.NullUUID{UUID: assignee, Valid: true},
		ID:          ticketID,
		SlaDeadline: newDeadline,
		FromUser:    uuid.NullUUID{UUID: fromUser, Valid: true},
	})
	if errors.Is(err, sql.ErrNoRows) {
		return errHandoverAssignmentChanged
	}
	return err
}

func (cfg *apiConfig) respondHandoverTxError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	var limitErr *UserLimitError
	if errors.As(err, &limitErr) {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), err)
		return
	}
	if errors.Is(err, errUserNotFound) {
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
	cfg.respondWithError(w, r, http.StatusInternalServerError, fallback, err)
}
