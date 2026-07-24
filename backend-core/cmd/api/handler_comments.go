package main

import (
	"net/http"

	"github.com/przem4l/remedylog/internal/database"
)

type parametersCreateComment struct {
	Content string `json:"content"`
}

func (cfg *apiConfig) handlerCommentsCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(r.Context(), ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}

	if !hasTicketAccess(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You don't have access to this ticket", nil)
		return
	}

	params := parametersCreateComment{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if params.Content == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Comment content cannot be empty", nil)
		return
	}

	if len(params.Content) > 5000 {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Comment content is too long (max 5000 chars)", nil)
		return
	}

	comment, err := cfg.DB.CreateComment(r.Context(), database.CreateCommentParams{
		TicketID: ticketID,
		UserID:   user.ID,
		Content:  params.Content,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't create comment", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
		TicketID: ticketID,
		UserID:   user.ID,
		Action:   "COMMENT_ADDED",
	})
	if errAudit != nil {
		cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", ticketID, "action", "COMMENT_ADDED")
	}

	cfg.respondWithJSON(w, http.StatusCreated, comment)
}

func (cfg *apiConfig) handlerCommentsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(r.Context(), ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}

	if !hasTicketAccess(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You don't have access to this ticket", nil)
		return
	}

	comments, err := cfg.DB.GetCommentsForTicket(r.Context(), ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch comments", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, comments)
}
