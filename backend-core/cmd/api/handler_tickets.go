package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"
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

	hours, err := cfg.DB.GetSLAHours(r.Context(), defaultPriority)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch SLA settings", err)
		return
	}
	deadline := time.Now().Add(time.Duration(hours) * time.Hour)

	ticket, err := cfg.DB.CreateTicket(r.Context(), database.CreateTicketParams{
		Title:       params.Title,
		Description: params.Description,
		UserID:      user.ID,
		Category:    mlRes.Category,
		Subcategory: dbSubcategory,
		Priority:    defaultPriority,
		SlaDeadline: sql.NullTime{Time: deadline, Valid: true},
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't create ticket", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_CREATED",
	})
	if errAudit != nil {
		log.Printf("Warning: Failed to create audit log: %v", errAudit)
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

func (cfg *apiConfig) handlerTicketsAssign(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketIDStr := r.PathValue("id")
	ticketID, err := uuid.Parse(ticketIDStr)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid ticket ID", err)
		return
	}

	limit, err := cfg.DB.GetRoleLimit(r.Context(), user.Role)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch role limits", err)
		return
	}

	count, err := cfg.DB.GetActiveTicketCount(r.Context(), uuid.NullUUID{UUID: user.ID, Valid: true})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't count active tickets", err)
		return
	}

	if count >= int64(limit) {
		respondWithError(w, http.StatusForbidden, "You have reached your active ticket limit", nil)
		return
	}

	ticket, err := cfg.DB.AssignTicket(r.Context(), database.AssignTicketParams{
		AssignedTo: uuid.NullUUID{UUID: user.ID, Valid: true},
		ID:         ticketID,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't assign ticket", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_ASSIGNED",
	})
	if errAudit != nil {
		log.Printf("Warning: Failed to create audit log: %v", errAudit)
	}

	respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsSuspend(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketIDStr := r.PathValue("id")
	ticketID, err := uuid.Parse(ticketIDStr)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid ticket ID", err)
		return
	}

	ticket, err := cfg.DB.SuspendTicket(r.Context(), database.SuspendTicketParams{
		ID:         ticketID,
		AssignedTo: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		respondWithError(w, http.StatusForbidden, "Cannot suspend this ticket. You might not be the assignee", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_SUSPENDED",
	})
	if errAudit != nil {
		log.Printf("Warning: Failed to create audit log: %v", errAudit)
	}

	respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsUnassign(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketIDStr := r.PathValue("id")
	ticketID, err := uuid.Parse(ticketIDStr)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid ticket ID", err)
		return
	}

	var ticket database.Ticket
	var dbErr error

	if getRoleLevel(user.Role) >= getRoleLevel("senior") {
		ticket, dbErr = cfg.DB.UnassignTicketAdmin(r.Context(), ticketID)
	} else {
		ticket, dbErr = cfg.DB.UnassignTicketOwner(r.Context(), database.UnassignTicketOwnerParams{
			ID:         ticketID,
			AssignedTo: uuid.NullUUID{UUID: user.ID, Valid: true},
		})
	}

	if dbErr != nil {
		respondWithError(w, http.StatusForbidden, "Cannot unassign. You might not be the assignee.", dbErr)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_UNASSIGNED",
	})
	if errAudit != nil {
		log.Printf("Warning: Failed to create audit log: %v", errAudit)
	}

	respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

type parametersForceAssign struct {
	AssignedTo uuid.UUID `json:"assigned_to"`
}

func (cfg *apiConfig) handlerTicketsForceAssign(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketIDStr := r.PathValue("id")
	ticketID, err := uuid.Parse(ticketIDStr)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid ticket ID", err)
		return
	}

	decoder := json.NewDecoder(r.Body)
	params := parametersForceAssign{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON payload", err)
		return
	}

	targetUser, err := cfg.DB.GetUserById(r.Context(), params.AssignedTo)
	if err != nil {
		respondWithError(w, http.StatusNotFound, "Target user not found", err)
		return
	}

	limit, err := cfg.DB.GetRoleLimit(r.Context(), targetUser.Role)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch role limits", err)
		return
	}
	count, err := cfg.DB.GetActiveTicketCount(r.Context(), uuid.NullUUID{UUID: targetUser.ID, Valid: true})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't count active tickets", err)
		return
	}
	if count >= int64(limit) {
		respondWithError(w, http.StatusForbidden, "Target user has already reached their active ticket limit!", nil)
		return
	}

	ticket, err := cfg.DB.ForceAssignTicket(r.Context(), database.ForceAssignTicketParams{
		AssignedTo: uuid.NullUUID{UUID: params.AssignedTo, Valid: true},
		ID:         ticketID,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't assign ticket", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_FORCE_ASSIGNED",
	})
	if errAudit != nil {
		log.Printf("Warning: Failed to create audit log: %v", errAudit)
	}

	respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}
