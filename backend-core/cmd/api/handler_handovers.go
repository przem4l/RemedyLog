package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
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
		cfg.respondWithError(w, r, http.StatusNotFound, "Ticket not found", err)
		return
	}
	if !ticket.AssignedTo.Valid || ticket.AssignedTo.UUID != user.ID {
		cfg.respondWithError(w, r, http.StatusForbidden, "You do not own this ticket", nil)
		return
	}

	targetUser, err := cfg.DB.GetUserById(ctx, params.ToUser)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Target user not found", err)
		return
	}

	if err := cfg.checkUserLimit(ctx, targetUser); err != nil {
		cfg.respondUserLimit(w, r, err, http.StatusBadRequest)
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
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't create handover request", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusCreated, handover)
}

func (cfg *apiConfig) handlerHandoversPending(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	handovers, err := cfg.DB.GetPendingHandoversForUser(ctx, user.ID)

	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch handovers", err)
		return
	}
	cfg.respondWithJSON(w, http.StatusOK, handovers)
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
		cfg.respondWithError(w, r, http.StatusNotFound, "Handover not found", err)
		return
	}
	if handover.ToUser != user.ID || handover.Status != "Pending" {
		cfg.respondWithError(w, r, http.StatusForbidden, "Cannot respond to this handover", nil)
		return
	}

	var updatedHandover database.TicketHandover

	switch params.Status {
	case "Accepted":
		if err := cfg.checkUserLimit(ctx, user); err != nil {
			cfg.respondUserLimit(w, r, err, http.StatusBadRequest)
			return
		}

		err := cfg.withTx(ctx, func(q database.Querier) error {
			var txErr error
			updatedHandover, txErr = q.UpdateHandoverStatus(ctx, database.UpdateHandoverStatusParams{
				ID:     handoverID,
				Status: "Accepted",
			})
			if txErr != nil {
				return txErr
			}
			return cfg.forceAssignHandoverTicket(ctx, q, handover.TicketID, user.ID)
		})
		if err != nil {
			cfg.respondHandoverTxError(w, r, err, "Couldn't accept handover")
			return
		}

		_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
			TicketID: handover.TicketID,
			UserID:   user.ID,
			Action:   "TICKET_HANDOVER_ACCEPTED",
		})
		if errAudit != nil {
			cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", handover.TicketID, "action", "TICKET_HANDOVER_ACCEPTED")
		}
	case "Rejected":
		updatedHandover, err = cfg.DB.UpdateHandoverStatus(ctx, database.UpdateHandoverStatusParams{
			ID:     handoverID,
			Status: "Rejected",
		})
		if err != nil {
			cfg.respondHandoverTxError(w, r, err, "Couldn't update handover status")
			return
		}

		_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
			TicketID: handover.TicketID,
			UserID:   user.ID,
			Action:   "TICKET_HANDOVER_REJECTED",
		})
		if errAudit != nil {
			cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", handover.TicketID, "action", "TICKET_HANDOVER_REJECTED")
		}
	default:
		cfg.respondWithError(w, r, http.StatusBadRequest, "Status must be Accepted or Rejected", nil)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, updatedHandover)
}

func (cfg *apiConfig) handlerHandoversGetAllPending(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	handovers, err := cfg.DB.GetAllPendingHandovers(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch pending handovers", err)
		return
	}
	cfg.respondWithJSON(w, http.StatusOK, handovers)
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
		cfg.respondWithError(w, r, http.StatusNotFound, "Handover not found", err)
		return
	}
	if handover.Status != "Pending" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Handover is not pending", nil)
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
			cfg.respondHandoverTxError(w, r, err, "Couldn't cancel handover")
			return
		}

		_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
			TicketID: handover.TicketID,
			UserID:   user.ID,
			Action:   "HANDOVER_ADMIN_CANCELLED",
		})
		if errAudit != nil {
			cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", handover.TicketID, "action", "HANDOVER_ADMIN_CANCELLED")
		}
		cfg.respondWithJSON(w, http.StatusOK, updatedHandover)

	case "accept":
		err := cfg.withTx(ctx, func(q database.Querier) error {
			var txErr error
			updatedHandover, txErr = q.UpdateHandoverStatusAdmin(ctx, database.UpdateHandoverStatusAdminParams{
				Status: "Accepted",
				ID:     handoverID,
			})
			if txErr != nil {
				return txErr
			}
			return cfg.forceAssignHandoverTicket(ctx, q, handover.TicketID, handover.ToUser)
		})
		if err != nil {
			cfg.respondHandoverTxError(w, r, err, "Couldn't accept handover")
			return
		}

		_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
			TicketID: handover.TicketID,
			UserID:   user.ID,
			Action:   "HANDOVER_ADMIN_ACCEPTED",
		})
		if errAudit != nil {
			cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", handover.TicketID, "action", "HANDOVER_ADMIN_ACCEPTED")
		}
		cfg.respondWithJSON(w, http.StatusOK, updatedHandover)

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
			if txErr != nil {
				return txErr
			}
			return cfg.forceAssignHandoverTicket(ctx, q, handover.TicketID, *params.TargetUserID)
		})
		if err != nil {
			cfg.respondHandoverTxError(w, r, err, "Couldn't reassign handover")
			return
		}

		_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
			TicketID: handover.TicketID,
			UserID:   user.ID,
			Action:   "HANDOVER_ADMIN_REASSIGNED",
		})
		if errAudit != nil {
			cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", handover.TicketID, "action", "HANDOVER_ADMIN_REASSIGNED")
		}
		cfg.respondWithJSON(w, http.StatusOK, updatedHandover)

	default:
		cfg.respondWithError(w, r, http.StatusBadRequest, "Invalid action. Must be 'accept', 'cancel', or 'reassign'", nil)
	}
}

func (cfg *apiConfig) forceAssignHandoverTicket(ctx context.Context, q database.Querier, ticketID, assignee uuid.UUID) error {
	ticket, err := q.GetTicketById(ctx, ticketID)
	if err != nil {
		return err
	}
	newDeadline, err := cfg.deadlineAfterSuspend(ctx, ticket, time.Now())
	if err != nil {
		return err
	}
	_, err = q.ForceAssignTicket(ctx, database.ForceAssignTicketParams{
		AssignedTo:  uuid.NullUUID{UUID: assignee, Valid: true},
		ID:          ticketID,
		SlaDeadline: newDeadline,
	})
	return err
}

func (cfg *apiConfig) respondHandoverTxError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	if errors.Is(err, sql.ErrNoRows) {
		cfg.respondWithError(w, r, http.StatusConflict, "Handover is not pending", err)
		return
	}
	cfg.respondWithError(w, r, http.StatusInternalServerError, fallback, err)
}
