package main

import (
	"context"
	"net/http"
	"time"

	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerCommentsCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}

	if !hasTicketAccess(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You don't have access to this ticket", nil)
		return
	}

	type parameters struct {
		Content string `json:"content"`
	}

	params := parameters{}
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

	comment, err := cfg.DB.CreateComment(ctx, database.CreateCommentParams{
		TicketID: ticketID,
		UserID:   user.ID,
		Content:  params.Content,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't create comment", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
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
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}

	if !hasTicketAccess(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You don't have access to this ticket", nil)
		return
	}

	comments, err := cfg.DB.GetCommentsForTicket(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch comments", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, comments)
}
