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

		_, err = cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
			TicketID: handover.TicketID,
			UserID:   user.ID,
			Action:   "TICKET_HANDOVER_ACCEPTED",
		})
		if err != nil {
			respondWithError(w, http.StatusInternalServerError, "Couldn't create audit log", err)
			return
		}
	case "Rejected":
		_, err := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
			TicketID: handover.TicketID,
			UserID:   user.ID,
			Action:   "TICKET_HANDOVER_REJECTED",
		})
		if err != nil {
			respondWithError(w, http.StatusInternalServerError, "Couldn't create audit log", err)
			return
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
