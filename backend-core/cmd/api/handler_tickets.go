package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerTicketsCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	type parameters struct {
		Title       string  `json:"title"`
		Description string  `json:"description"`
		Priority    string  `json:"priority,omitempty"`
		Category    string  `json:"category"`
		Subcategory *string `json:"subcategory"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if params.Title == "" || params.Description == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Title and description are required", nil)
		return
	}
	if params.Category == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Category is required. Use /api/tickets/suggest-category if needed.", nil)
		return
	}

	if len(params.Title) > 255 {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Title is too long (max 255 chars)", nil)
		return
	}
	if len(params.Description) > 10000 {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Description is too long (max 10000 chars)", nil)
		return
	}

	var dbSubcategory sql.NullString
	if params.Subcategory != nil {
		trimmed := strings.TrimSpace(*params.Subcategory)
		if trimmed != "" {
			dbSubcategory = sql.NullString{String: trimmed, Valid: true}
		}
	}

	priority := params.Priority
	if priority == "" {
		priority = ticketPriorityLow
	}
	validPriorities := map[string]bool{ticketPriorityLow: true, ticketPriorityMedium: true, ticketPriorityHigh: true, ticketPriorityCritical: true}
	if !validPriorities[priority] {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Invalid priority level", nil)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	hours, err := cfg.DB.GetSLAHours(ctx, priority)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch SLA settings", err)
		return
	}
	deadline, err := cfg.computeSLADeadline(ctx, time.Now(), hours)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't calculate SLA deadline", err)
		return
	}

	assignedTo, err := cfg.selectAutoAssignee(ctx, cfg.DB, user.ID, params.Category, dbSubcategory)
	if err != nil {
		cfg.respondAutoRouteError(w, r, err)
		return
	}

	createParams := database.CreateTicketParams{
		Title:       params.Title,
		Description: params.Description,
		UserID:      user.ID,
		Category:    params.Category,
		Subcategory: dbSubcategory,
		Priority:    priority,
		SlaDeadline: sql.NullTime{Time: deadline, Valid: true},
		AssignedTo:  assignedTo,
	}

	var ticket database.Ticket
	if assignedTo.Valid {
		assigneeID := assignedTo.UUID
		err = cfg.withTx(ctx, func(q database.Querier) error {
			tech, txErr := q.GetUserById(ctx, assigneeID)
			if txErr != nil {
				return txErr
			}
			if txErr := cfg.lockAndCheckUserLimit(ctx, q, tech); txErr != nil {
				var limitErr *UserLimitError
				if !errors.As(txErr, &limitErr) {
					return txErr
				}
				if cfg.Logger != nil {
					cfg.Logger.Warn("auto-route skipped: assignee at capacity", "assignee_id", assigneeID, "ticket_title", params.Title)
				}
				createParams.AssignedTo = uuid.NullUUID{}
			}
			var createErr error
			ticket, createErr = q.CreateTicket(ctx, createParams)
			return createErr
		})
	} else {
		ticket, err = cfg.DB.CreateTicket(ctx, createParams)
	}
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't create ticket", err)
		return
	}

	cfg.audit(ctx, ticket.ID, user.ID, "TICKET_CREATED")
	if ticket.AssignedTo.Valid {
		cfg.audit(ctx, ticket.ID, user.ID, "AUTO_ROUTED")
	}

	if cfg.ActiveTicketsGauge != nil {
		cfg.ActiveTicketsGauge.Inc()
	}

	cfg.notifyAssigned(ctx, ticket, user.ID)

	cfg.respondWithJSON(w, http.StatusCreated, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsGetByID(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticket, ok := cfg.loadTicketWithAccess(w, r, ctx, user, ticketID)
	if !ok {
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsAssign(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	if _, err := cfg.DB.GetTicketById(ctx, ticketID); err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Couldn't find ticket", err)
		return
	}

	var ticket database.Ticket
	err := cfg.withTx(ctx, func(q database.Querier) error {
		if txErr := cfg.lockAndCheckUserLimit(ctx, q, user); txErr != nil {
			return txErr
		}
		var assignErr error
		ticket, assignErr = q.AssignTicket(ctx, database.AssignTicketParams{
			AssignedTo: uuid.NullUUID{UUID: user.ID, Valid: true},
			ID:         ticketID,
		})
		return assignErr
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusForbidden, "Ticket is already assigned. Use handover or force-assign.", err)
			return
		}
		cfg.respondUserLimit(w, r, err, http.StatusForbidden, "Couldn't assign ticket")
		return
	}

	cfg.audit(ctx, ticket.ID, user.ID, "TICKET_ASSIGNED")
	cfg.notifyAssigned(ctx, ticket, user.ID)

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsSuspend(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	if _, err := cfg.DB.GetTicketById(ctx, ticketID); err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Couldn't find ticket", err)
		return
	}

	ticket, err := cfg.DB.SuspendTicket(ctx, database.SuspendTicketParams{
		ID:         ticketID,
		AssignedTo: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		cfg.respondForbiddenOrInternal(w, r, "Cannot suspend this ticket. You might not be the assignee", err)
		return
	}

	cfg.audit(ctx, ticket.ID, user.ID, "TICKET_SUSPENDED")

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsUnassign(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	newDeadline, err := cfg.extendSLAIfSuspended(ctx, cfg.DB, ticketID, time.Now())
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusNotFound, "Ticket not found", err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't recalculate SLA deadline", err)
		return
	}

	var ticket database.Ticket
	var dbErr error

	if getRoleLevel(user.Role) >= getRoleLevel("senior") {
		ticket, dbErr = cfg.DB.UnassignTicketAdmin(ctx, database.UnassignTicketAdminParams{
			ID:          ticketID,
			SlaDeadline: newDeadline,
		})
	} else {
		ticket, dbErr = cfg.DB.UnassignTicketOwner(ctx, database.UnassignTicketOwnerParams{
			ID:          ticketID,
			AssignedTo:  uuid.NullUUID{UUID: user.ID, Valid: true},
			SlaDeadline: newDeadline,
		})
	}

	if dbErr != nil {
		cfg.respondForbiddenOrInternal(w, r, "Cannot unassign. You might not be the assignee.", dbErr)
		return
	}

	cfg.audit(ctx, ticket.ID, user.ID, "TICKET_UNASSIGNED")

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsForceAssign(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	type parameters struct {
		AssignedTo uuid.UUID `json:"assigned_to"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	targetUser, err := cfg.DB.GetUserById(ctx, params.AssignedTo)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Target user not found", err)
		return
	}

	var ticket database.Ticket
	err = cfg.withTx(ctx, func(q database.Querier) error {
		if txErr := cfg.lockAndCheckUserLimit(ctx, q, targetUser); txErr != nil {
			return txErr
		}
		newDeadline, txErr := cfg.extendSLAIfSuspended(ctx, q, ticketID, time.Now())
		if txErr != nil {
			return txErr
		}
		var assignErr error
		ticket, assignErr = q.ForceAssignTicket(ctx, database.ForceAssignTicketParams{
			AssignedTo:  uuid.NullUUID{UUID: params.AssignedTo, Valid: true},
			ID:          ticketID,
			SlaDeadline: newDeadline,
		})
		return assignErr
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusNotFound, "Ticket not found", err)
			return
		}
		cfg.respondUserLimit(w, r, err, http.StatusForbidden, "Couldn't assign ticket")
		return
	}

	cfg.audit(ctx, ticket.ID, user.ID, "TICKET_FORCE_ASSIGNED")
	cfg.notifyAssigned(ctx, ticket, user.ID)

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsResume(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	newDeadline, err := cfg.extendSLAIfSuspended(ctx, cfg.DB, ticketID, time.Now())
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusNotFound, "Ticket not found", err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't recalculate SLA deadline", err)
		return
	}

	ticket, err := cfg.DB.ResumeTicket(ctx, database.ResumeTicketParams{
		ID:          ticketID,
		AssignedTo:  uuid.NullUUID{UUID: user.ID, Valid: true},
		SlaDeadline: newDeadline,
	})
	if err != nil {
		cfg.respondForbiddenOrInternal(w, r, "Cannot resume this ticket. It might not be suspended or you are not the assignee", err)
		return
	}

	cfg.audit(ctx, ticket.ID, user.ID, "TICKET_RESUMED")

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsSuggestCategory(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	type parameters struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if params.Title == "" || params.Description == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Title and description are required", nil)
		return
	}

	mlResponse, err := cfg.MLClient.CategorizeTicket(ctx, params.Title, params.Description)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "ML prediction failed", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, categorySuggestionFromML(mlResponse))
}

func (cfg *apiConfig) handlerTicketsResolve(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	existing, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Couldn't get ticket", err)
		return
	}
	if existing.IsSuspended {
		cfg.respondWithError(w, r, http.StatusConflict, "Resume the ticket before resolving", nil)
		return
	}

	ticket, err := cfg.DB.ResolveTicket(ctx, database.ResolveTicketParams{
		ID:         ticketID,
		AssignedTo: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		cfg.respondForbiddenOrInternal(w, r, "Cannot resolve this ticket. It might be closed or you are not the assignee", err)
		return
	}

	cfg.audit(ctx, ticket.ID, user.ID, "TICKET_RESOLVED")

	if cfg.ActiveTicketsGauge != nil {
		cfg.ActiveTicketsGauge.Dec()
	}
	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsClientApprove(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	if _, err := cfg.DB.GetTicketById(ctx, ticketID); err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Couldn't find ticket", err)
		return
	}

	ticket, err := cfg.DB.ClientApproveTicket(ctx, database.ClientApproveTicketParams{
		ID:     ticketID,
		UserID: user.ID,
	})
	if err != nil {
		cfg.respondForbiddenOrInternal(w, r, "Cannot approve this ticket. You might not be the owner or it is not solved.", err)
		return
	}

	cfg.audit(ctx, ticket.ID, user.ID, "TICKET_CLIENT_APPROVED")

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsClose(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.CloseTicket(ctx, ticketID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusConflict, "Ticket must be Client Approved before closing", err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Cannot close this ticket.", err)
		return
	}

	cfg.audit(ctx, ticket.ID, user.ID, "TICKET_CLOSED")

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}
