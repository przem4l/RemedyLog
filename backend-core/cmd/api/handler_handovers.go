package main

import (
	"database/sql"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerHandoversCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketID, ok := parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	type parameters struct {
		ToUser uuid.UUID `json:"to_user"`
		Reason string    `json:"reason"`
	}

	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON", err)
		return
	}

	ticket, err := cfg.DB.GetTicketById(r.Context(), ticketID)
	if err != nil {
		respondWithError(w, http.StatusNotFound, "Ticket not found", err)
		return
	}
	if !ticket.AssignedTo.Valid || ticket.AssignedTo.UUID != user.ID {
		respondWithError(w, http.StatusForbidden, "You do not own this ticket", nil)
		return
	}

	targetUser, err := cfg.DB.GetUserById(r.Context(), params.ToUser)
	if err != nil {
		respondWithError(w, http.StatusNotFound, "Target user not found", err)
		return
	}

	if err := cfg.checkUserLimit(r.Context(), targetUser); err != nil {
		respondWithError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	var dbReason sql.NullString
	if params.Reason != "" {
		dbReason = sql.NullString{String: params.Reason, Valid: true}
	}

	handover, err := cfg.DB.CreateHandover(r.Context(), database.CreateHandoverParams{
		ID:       uuid.New(),
		TicketID: ticketID,
		FromUser: user.ID,
		ToUser:   targetUser.ID,
		Reason:   dbReason,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't create handover request", err)
		return
	}

	respondWithJSON(w, http.StatusCreated, handover)
}

func (cfg *apiConfig) handlerHandoversPending(w http.ResponseWriter, r *http.Request, user database.User) {
	handovers, err := cfg.DB.GetPendingHandoversForUser(r.Context(), user.ID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch handovers", err)
		return
	}
	respondWithJSON(w, http.StatusOK, handovers)
}

func (cfg *apiConfig) handlerHandoversRespond(w http.ResponseWriter, r *http.Request, user database.User) {
	handoverID, ok := parseUUIDParam(w, r, "id", "Invalid handover ID")
	if !ok {
		return
	}

	type parameters struct {
		Status string `json:"status"`
	}
	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON", err)
		return
	}

	handover, err := cfg.DB.GetHandover(r.Context(), handoverID)
	if err != nil {
		respondWithError(w, http.StatusNotFound, "Handover not found", err)
		return
	}
	if handover.ToUser != user.ID || handover.Status != "Pending" {
		respondWithError(w, http.StatusForbidden, "Cannot respond to this handover", nil)
		return
	}

	switch params.Status {
	case "Accepted":
		if err := cfg.checkUserLimit(r.Context(), user); err != nil {
			respondWithError(w, http.StatusBadRequest, err.Error(), nil)
			return
		}

		_, err := cfg.DB.AssignTicket(r.Context(), database.AssignTicketParams{
			AssignedTo: uuid.NullUUID{UUID: user.ID, Valid: true},
			ID:         handover.TicketID,
		})
		if err != nil {
			respondWithError(w, http.StatusInternalServerError, "Couldn't assign ticket", err)
			return
		}

		_, errAudit := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
			TicketID: handover.TicketID,
			UserID:   user.ID,
			Action:   "TICKET_HANDOVER_ACCEPTED",
		})
		if errAudit != nil {
			cfg.Logger.Warn("Failed to create audit log", "error", errAudit)
		}
	case "Rejected":
		_, errAudit := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
			TicketID: handover.TicketID,
			UserID:   user.ID,
			Action:   "TICKET_HANDOVER_REJECTED",
		})
		if errAudit != nil {
			cfg.Logger.Warn("Failed to create audit log", "error", errAudit)
		}
	default:
		respondWithError(w, http.StatusBadRequest, "Status must be Accepted or Rejected", nil)
		return
	}

	updatedHandover, err := cfg.DB.UpdateHandoverStatus(r.Context(), database.UpdateHandoverStatusParams{
		ID:     handoverID,
		Status: params.Status,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't update handover status", err)
		return
	}

	respondWithJSON(w, http.StatusOK, updatedHandover)
}

func (cfg *apiConfig) handlerHandoversGetAllPending(w http.ResponseWriter, r *http.Request, user database.User) {
	handovers, err := cfg.DB.GetAllPendingHandovers(r.Context())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch pending handovers", err)
		return
	}
	respondWithJSON(w, http.StatusOK, handovers)
}

type parametersAdminResolve struct {
	Action       string     `json:"action"`
	TargetUserID *uuid.UUID `json:"target_user_id,omitempty"`
}

func (cfg *apiConfig) handlerHandoversAdminResolve(w http.ResponseWriter, r *http.Request, user database.User) {
	handoverID, ok := parseUUIDParam(w, r, "id", "Invalid handover ID")
	if !ok {
		return
	}

	decoder := json.NewDecoder(r.Body)
	params := parametersAdminResolve{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON payload", err)
		return
	}

	handover, err := cfg.DB.GetHandover(r.Context(), handoverID)
	if err != nil {
		respondWithError(w, http.StatusNotFound, "Handover not found", err)
		return
	}
	if handover.Status != "Pending" {
		respondWithError(w, http.StatusBadRequest, "Handover is not pending", nil)
		return
	}

	switch params.Action {
	case "cancel":
		updatedHandover, err := cfg.DB.UpdateHandoverStatusAdmin(r.Context(), database.UpdateHandoverStatusAdminParams{
			Status: "Cancelled",
			ID:     handoverID,
		})
		if err != nil {
			respondWithError(w, http.StatusInternalServerError, "Couldn't cancel handover", err)
			return
		}

		_, errAudit := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
			TicketID: handover.TicketID,
			UserID:   user.ID,
			Action:   "HANDOVER_ADMIN_CANCELLED",
		})
		if errAudit != nil {
			cfg.Logger.Warn("Failed to create audit log", "error", errAudit)
		}
		respondWithJSON(w, http.StatusOK, updatedHandover)

	case "accept":
		updatedHandover, err := cfg.DB.UpdateHandoverStatusAdmin(r.Context(), database.UpdateHandoverStatusAdminParams{
			Status: "Accepted",
			ID:     handoverID,
		})
		if err != nil {
			respondWithError(w, http.StatusInternalServerError, "Couldn't update handover status", err)
			return
		}
		_, err = cfg.DB.AssignTicket(r.Context(), database.AssignTicketParams{
			AssignedTo: uuid.NullUUID{UUID: handover.ToUser, Valid: true},
			ID:         handover.TicketID,
		})
		if err != nil {
			respondWithError(w, http.StatusInternalServerError, "Handover accepted but couldn't assign ticket", err)
			return
		}

		_, errAudit := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
			TicketID: handover.TicketID,
			UserID:   user.ID,
			Action:   "HANDOVER_ADMIN_ACCEPTED",
		})
		if errAudit != nil {
			cfg.Logger.Warn("Failed to create audit log", "error", errAudit)
		}
		respondWithJSON(w, http.StatusOK, updatedHandover)

	case "reassign":
		if params.TargetUserID == nil {
			respondWithError(w, http.StatusBadRequest, "Target user ID is required for reassign", nil)
			return
		}

		updatedHandover, err := cfg.DB.UpdateHandoverStatusAdmin(r.Context(), database.UpdateHandoverStatusAdminParams{
			Status: "Cancelled",
			ID:     handoverID,
		})
		if err != nil {
			respondWithError(w, http.StatusInternalServerError, "Couldn't update handover status", err)
			return
		}

		_, err = cfg.DB.ForceAssignTicket(r.Context(), database.ForceAssignTicketParams{
			AssignedTo: uuid.NullUUID{UUID: *params.TargetUserID, Valid: true},
			ID:         handover.TicketID,
		})
		if err != nil {
			respondWithError(w, http.StatusInternalServerError, "Handover cancelled but couldn't force assign ticket", err)
			return
		}

		_, errAudit := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
			TicketID: handover.TicketID,
			UserID:   user.ID,
			Action:   "HANDOVER_ADMIN_REASSIGNED",
		})
		if errAudit != nil {
			cfg.Logger.Warn("Failed to create audit log", "error", errAudit)
		}
		respondWithJSON(w, http.StatusOK, updatedHandover)

	default:
		respondWithError(w, http.StatusBadRequest, "Invalid action. Must be 'accept', 'cancel', or 'reassign'", nil)
	}
}
