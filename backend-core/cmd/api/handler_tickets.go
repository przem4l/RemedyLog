package main

import (
	"encoding/json"
	"net/http"

	"github.com/przem4l/remedylog/internal/database"
)

type parametersCreateTicket struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

func (cfg *apiConfig) handlerTicketsCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	decoder := json.NewDecoder(r.Body)
	params := parametersCreateTicket{}
	err := decoder.Decode(&params)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON payload", err)
		return
	}
	if params.Title == "" || params.Description == "" {
		respondWithError(w, http.StatusBadRequest, "Title and description are required", nil)
		return
	}

	ticket, err := cfg.DB.CreateTicket(r.Context(), database.CreateTicketParams{
		Title:       params.Title,
		Description: params.Description,
		UserID:      user.ID,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't create ticket", err)
		return
	}
	respondWithJSON(w, http.StatusCreated, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	tickets, err := cfg.DB.GetTicketsForUser(r.Context(), user.ID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch tickets", err)
		return
	}

	respondWithJSON(w, http.StatusOK, databaseTicketsToTickets(tickets))
}
