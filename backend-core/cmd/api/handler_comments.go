package main

import (
	"encoding/json"
	"net/http"

	"github.com/przem4l/remedylog/internal/database"
)

type parametersCreateComment struct {
	Content string `json:"content"`
}

func (cfg *apiConfig) handlerCommentsCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketID, ok := parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(r.Context(), ticketID)
	if err != nil {
		respondWithError(w, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}

	if !hasTicketAccess(user, ticket) {
		respondWithError(w, http.StatusForbidden, "You don't have access to this ticket", nil)
		return
	}

	decoder := json.NewDecoder(r.Body)
	params := parametersCreateComment{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON payload", err)
		return
	}

	if params.Content == "" {
		respondWithError(w, http.StatusBadRequest, "Comment content cannot be empty", nil)
		return
	}

	if len(params.Content) > 5000 {
		respondWithError(w, http.StatusBadRequest, "Comment content is too long (max 5000 chars)", nil)
		return
	}

	comment, err := cfg.DB.CreateComment(r.Context(), database.CreateCommentParams{
		TicketID: ticketID,
		UserID:   user.ID,
		Content:  params.Content,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't create comment", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
		TicketID: ticketID,
		UserID:   user.ID,
		Action:   "COMMENT_ADDED",
	})
	if errAudit != nil {
		cfg.Logger.Warn("Failed to create audit log", "error", errAudit)
	}

	respondWithJSON(w, http.StatusCreated, comment)
}

func (cfg *apiConfig) handlerCommentsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketID, ok := parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(r.Context(), ticketID)
	if err != nil {
		respondWithError(w, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}

	if !hasTicketAccess(user, ticket) {
		respondWithError(w, http.StatusForbidden, "You don't have access to this ticket", nil)
		return
	}

	comments, err := cfg.DB.GetCommentsForTicket(r.Context(), ticketID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch comments", err)
		return
	}

	respondWithJSON(w, http.StatusOK, comments)
}
