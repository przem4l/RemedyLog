package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/przem4l/remedylog/internal/database"
)

type parametersCreateTicket struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

func calculateSLA(priority string) sql.NullTime {
	var hours time.Duration
	switch priority {
	case "Critical":
		hours = 1
	case "High":
		hours = 4
	case "Medium":
		hours = 24
	default:
		hours = 48
	}
	deadline := time.Now().Add(hours * time.Hour)
	return sql.NullTime{Time: deadline, Valid: true}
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

	mlRes, err := cfg.MLClient.CategorizeTicket(params.Title, params.Description)
	if err != nil {
		log.Printf("Warning: ML categorization failed: %v", err)
		mlRes.Category = "Other"
		mlRes.Subcategory = nil
	}

	var dbSubcategory sql.NullString
	if mlRes.Subcategory != nil {
		dbSubcategory = sql.NullString{String: *mlRes.Subcategory, Valid: true}
	} else {
		dbSubcategory = sql.NullString{Valid: false}
	}

	defaultPriority := "Low"

	ticket, err := cfg.DB.CreateTicket(r.Context(), database.CreateTicketParams{
		Title:       params.Title,
		Description: params.Description,
		UserID:      user.ID,
		Category:    mlRes.Category,
		Subcategory: dbSubcategory,
		Priority:    defaultPriority,
		SlaDeadline: calculateSLA(defaultPriority),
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
