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

	title, err := ticketTitleField.validate(params.Title, true)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), err)
		return
	}
	description, err := ticketDescriptionField.validate(params.Description, true)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), err)
		return
	}
	if params.Category == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Category is required. Use /api/tickets/suggest-category if needed.", nil)
		return
	}

	var dbSubcategory sql.NullString
	if params.Subcategory != nil {
		trimmed := strings.TrimSpace(*params.Subcategory)
		if trimmed != "" {
			dbSubcategory = sql.NullString{String: trimmed, Valid: true}
		}
	}

	if !validTicketCategory(params.Category, dbSubcategory.String, dbSubcategory.Valid) {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Unknown category or subcategory", nil)
		return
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
		Title:       title,
		Description: description,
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
				if !isAssignmentRefusal(txErr) {
					return txErr
				}
				if cfg.Logger != nil {
					cfg.Logger.Warn("auto-route skipped: assignee at capacity or not staff", "assignee_id", assigneeID, "reason", txErr.Error())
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

	existing, ok := cfg.loadVisibleTicket(w, r, ctx, user, ticketID)
	if !ok {
		return
	}
	if existing.DeletedAt.Valid {
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketInTrash, nil)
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
		cfg.respondUserLimit(w, r, err, "Couldn't assign ticket")
		return
	}

	cfg.audit(ctx, ticket.ID, user.ID, "TICKET_ASSIGNED")
	cfg.notifyAssigned(ctx, ticket, user.ID)

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func isAssignee(user database.User, ticket database.Ticket) bool {
	return ticket.AssignedTo.Valid && ticket.AssignedTo.UUID == user.ID
}

// respondTransitionError maps a failed compare-and-set transition. The
// handler has already checked permission and state on the row it loaded, so
// no matching row means the ticket changed in between: 409.
func (cfg *apiConfig) respondTransitionError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketChanged, err)
		return
	}
	cfg.respondWithError(w, r, http.StatusInternalServerError, "Something went wrong on our end", err)
}

func (cfg *apiConfig) handlerTicketsSuspend(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	existing, ok := cfg.loadVisibleTicket(w, r, ctx, user, ticketID)
	if !ok {
		return
	}
	switch {
	case !isAssignee(user, existing):
		cfg.respondWithError(w, r, http.StatusForbidden, msgNotTicketAssignee, nil)
		return
	case existing.DeletedAt.Valid:
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketInTrash, nil)
		return
	case isTerminalTicketStatus(existing.Status):
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketTerminal, nil)
		return
	case existing.IsSuspended:
		cfg.respondWithError(w, r, http.StatusConflict, "Ticket is already suspended", nil)
		return
	}

	ticket, err := cfg.DB.SuspendTicket(ctx, database.SuspendTicketParams{
		ID:         ticketID,
		AssignedTo: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		cfg.respondTransitionError(w, r, err)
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

	existing, ok := cfg.loadVisibleTicket(w, r, ctx, user, ticketID)
	if !ok {
		return
	}
	senior := getRoleLevel(user.Role) >= roleLevelSenior
	switch {
	case !senior && !isAssignee(user, existing):
		cfg.respondWithError(w, r, http.StatusForbidden, msgNotTicketAssignee, nil)
		return
	case existing.DeletedAt.Valid:
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketInTrash, nil)
		return
	case isTerminalTicketStatus(existing.Status):
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketTerminal, nil)
		return
	case !existing.AssignedTo.Valid:
		cfg.respondWithError(w, r, http.StatusConflict, "Ticket is not assigned", nil)
		return
	}

	// The deadline is computed from the suspended_at and sla_deadline read
	// above; the update only applies if both still hold those values.
	newDeadline, err := cfg.deadlineAfterSuspend(ctx, existing, time.Now())
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't recalculate SLA deadline", err)
		return
	}

	var ticket database.Ticket
	if senior {
		ticket, err = cfg.DB.UnassignTicketAdmin(ctx, database.UnassignTicketAdminParams{
			ID:                  ticketID,
			SlaDeadline:         newDeadline,
			ExpectedSuspendedAt: existing.SuspendedAt,
			ExpectedSlaDeadline: existing.SlaDeadline,
		})
	} else {
		ticket, err = cfg.DB.UnassignTicketOwner(ctx, database.UnassignTicketOwnerParams{
			ID:                  ticketID,
			AssignedTo:          uuid.NullUUID{UUID: user.ID, Valid: true},
			SlaDeadline:         newDeadline,
			ExpectedSuspendedAt: existing.SuspendedAt,
			ExpectedSlaDeadline: existing.SlaDeadline,
		})
	}
	if err != nil {
		cfg.respondTransitionError(w, r, err)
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

	existing, ok := cfg.loadVisibleTicket(w, r, ctx, user, ticketID)
	if !ok {
		return
	}
	if existing.DeletedAt.Valid {
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketInTrash, nil)
		return
	}
	if isTerminalTicketStatus(existing.Status) {
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketTerminal, nil)
		return
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}
	if params.AssignedTo == uuid.Nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, "assigned_to is required", nil)
		return
	}

	targetUser, err := cfg.DB.GetUserById(ctx, params.AssignedTo)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Target user not found", err)
		return
	}
	if !isStaffRole(targetUser.Role) {
		cfg.respondWithError(w, r, http.StatusBadRequest, msgAssigneeNotStaff, nil)
		return
	}

	var ticket database.Ticket
	err = cfg.withTx(ctx, func(q database.Querier) error {
		if txErr := cfg.lockAndCheckUserLimit(ctx, q, targetUser); txErr != nil {
			return txErr
		}
		// Read after the lock; the update only applies if suspended_at and
		// sla_deadline still hold the values the deadline was computed from.
		current, txErr := q.GetTicketById(ctx, ticketID)
		if txErr != nil {
			return txErr
		}
		newDeadline, txErr := cfg.deadlineAfterSuspend(ctx, current, time.Now())
		if txErr != nil {
			return txErr
		}
		var assignErr error
		ticket, assignErr = q.ForceAssignTicket(ctx, database.ForceAssignTicketParams{
			AssignedTo:          uuid.NullUUID{UUID: params.AssignedTo, Valid: true},
			ID:                  ticketID,
			SlaDeadline:         newDeadline,
			ExpectedSuspendedAt: current.SuspendedAt,
			ExpectedSlaDeadline: current.SlaDeadline,
		})
		return assignErr
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusConflict, msgTicketChanged, err)
			return
		}
		if errors.Is(err, errLockedUserMissing) {
			cfg.respondWithError(w, r, http.StatusNotFound, "Target user not found", err)
			return
		}
		cfg.respondUserLimit(w, r, err, "Couldn't assign ticket")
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

	existing, ok := cfg.loadVisibleTicket(w, r, ctx, user, ticketID)
	if !ok {
		return
	}
	switch {
	case !isAssignee(user, existing):
		cfg.respondWithError(w, r, http.StatusForbidden, msgNotTicketAssignee, nil)
		return
	case existing.DeletedAt.Valid:
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketInTrash, nil)
		return
	case !existing.IsSuspended:
		cfg.respondWithError(w, r, http.StatusConflict, "Ticket is not suspended", nil)
		return
	}

	// The deadline is computed from the suspended_at and sla_deadline read
	// above; the update only applies if both still hold those values.
	newDeadline, err := cfg.deadlineAfterSuspend(ctx, existing, time.Now())
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't recalculate SLA deadline", err)
		return
	}

	ticket, err := cfg.DB.ResumeTicket(ctx, database.ResumeTicketParams{
		ID:                  ticketID,
		AssignedTo:          uuid.NullUUID{UUID: user.ID, Valid: true},
		SlaDeadline:         newDeadline,
		ExpectedSuspendedAt: existing.SuspendedAt,
		ExpectedSlaDeadline: existing.SlaDeadline,
	})
	if err != nil {
		cfg.respondTransitionError(w, r, err)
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

	if strings.TrimSpace(params.Title) == "" || strings.TrimSpace(params.Description) == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Title and description are required", nil)
		return
	}

	// The ML service rejects longer input with 422; truncate to its limits.
	title := truncateRunes(params.Title, mlTitleMaxRunes)
	description := truncateRunes(params.Description, mlDescriptionMaxRunes)

	mlResponse, err := cfg.MLClient.CategorizeTicket(ctx, title, description)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusServiceUnavailable, "Category suggestion is unavailable", err)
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

	existing, ok := cfg.loadVisibleTicket(w, r, ctx, user, ticketID)
	if !ok {
		return
	}
	switch {
	case !isAssignee(user, existing):
		cfg.respondWithError(w, r, http.StatusForbidden, msgNotTicketAssignee, nil)
		return
	case existing.DeletedAt.Valid:
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketInTrash, nil)
		return
	case isTerminalTicketStatus(existing.Status):
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketTerminal, nil)
		return
	case existing.IsSuspended:
		cfg.respondWithError(w, r, http.StatusConflict, "Resume the ticket before resolving", nil)
		return
	}

	ticket, err := cfg.DB.ResolveTicket(ctx, database.ResolveTicketParams{
		ID:         ticketID,
		AssignedTo: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		cfg.respondTransitionError(w, r, err)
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

	existing, ok := cfg.loadVisibleTicket(w, r, ctx, user, ticketID)
	if !ok {
		return
	}
	switch {
	case existing.UserID != user.ID:
		cfg.respondWithError(w, r, http.StatusForbidden, "Only the ticket owner can approve it", nil)
		return
	case existing.DeletedAt.Valid:
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketInTrash, nil)
		return
	case existing.Status != ticketStatusSolved:
		cfg.respondWithError(w, r, http.StatusConflict, "Only a solved ticket can be approved", nil)
		return
	}

	ticket, err := cfg.DB.ClientApproveTicket(ctx, database.ClientApproveTicketParams{
		ID:     ticketID,
		UserID: user.ID,
	})
	if err != nil {
		cfg.respondTransitionError(w, r, err)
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

	existing, ok := cfg.loadVisibleTicket(w, r, ctx, user, ticketID)
	if !ok {
		return
	}
	if existing.DeletedAt.Valid {
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketInTrash, nil)
		return
	}
	if existing.Status != ticketStatusClientApproved {
		cfg.respondWithError(w, r, http.StatusConflict, "Ticket must be Client Approved before closing", nil)
		return
	}

	ticket, err := cfg.DB.CloseTicket(ctx, ticketID)
	if err != nil {
		cfg.respondTransitionError(w, r, err)
		return
	}

	cfg.audit(ctx, ticket.ID, user.ID, "TICKET_CLOSED")

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}
