package main

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/google/uuid"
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
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), nil)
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

	switch params.Status {
	case "Accepted":
		if err := cfg.checkUserLimit(ctx, user); err != nil {
			cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), nil)
			return
		}

		_, err := cfg.DB.AssignTicket(ctx, database.AssignTicketParams{
			AssignedTo: uuid.NullUUID{UUID: user.ID, Valid: true},
			ID:         handover.TicketID,
		})
		if err != nil {
			cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't assign ticket", err)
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

	updatedHandover, err := cfg.DB.UpdateHandoverStatus(ctx, database.UpdateHandoverStatusParams{
		ID:     handoverID,
		Status: params.Status,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't update handover status", err)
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

	switch params.Action {
	case "cancel":
		updatedHandover, err := cfg.DB.UpdateHandoverStatusAdmin(ctx, database.UpdateHandoverStatusAdminParams{
			Status: "Cancelled",
			ID:     handoverID,
		})
		if err != nil {
			cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't cancel handover", err)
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
		updatedHandover, err := cfg.DB.UpdateHandoverStatusAdmin(ctx, database.UpdateHandoverStatusAdminParams{
			Status: "Accepted",
			ID:     handoverID,
		})
		if err != nil {
			cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't update handover status", err)
			return
		}
		_, err = cfg.DB.AssignTicket(ctx, database.AssignTicketParams{
			AssignedTo: uuid.NullUUID{UUID: handover.ToUser, Valid: true},
			ID:         handover.TicketID,
		})
		if err != nil {
			cfg.respondWithError(w, r, http.StatusInternalServerError, "Handover accepted but couldn't assign ticket", err)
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

		updatedHandover, err := cfg.DB.UpdateHandoverStatusAdmin(ctx, database.UpdateHandoverStatusAdminParams{
			Status: "Cancelled",
			ID:     handoverID,
		})
		if err != nil {
			cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't update handover status", err)
			return
		}

		_, err = cfg.DB.ForceAssignTicket(ctx, database.ForceAssignTicketParams{
			AssignedTo: uuid.NullUUID{UUID: *params.TargetUserID, Valid: true},
			ID:         handover.TicketID,
		})
		if err != nil {
			cfg.respondWithError(w, r, http.StatusInternalServerError, "Handover cancelled but couldn't force assign ticket", err)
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
