package main

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

type parametersCreateComment struct {
	Content string `json:"content"`
}

func (cfg *apiConfig) handlerCommentsCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketIDStr := r.PathValue("id")
	ticketID, err := uuid.Parse(ticketIDStr)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid ticket ID", err)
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

	comment, err := cfg.DB.CreateComment(r.Context(), database.CreateCommentParams{
		TicketID: ticketID,
		UserID:   user.ID,
		Content:  params.Content,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't create comment", err)
		return
	}

	_, _ = cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
		TicketID: ticketID,
		UserID:   user.ID,
		Action:   "COMMENT_ADDED",
	})

	respondWithJSON(w, http.StatusCreated, comment)
}

func (cfg *apiConfig) handlerCommentsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketIDStr := r.PathValue("id")
	ticketID, err := uuid.Parse(ticketIDStr)

	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid ticket ID", err)
		return
	}

	comments, err := cfg.DB.GetCommentsForTicket(r.Context(), ticketID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch comments", err)
		return
	}

	respondWithJSON(w, http.StatusOK, comments)
}
