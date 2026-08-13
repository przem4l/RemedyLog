package main

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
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
		dbSubcategory = sql.NullString{String: *params.Subcategory, Valid: true}
	} else {
		dbSubcategory = sql.NullString{Valid: false}
	}

	priority := params.Priority
	if priority == "" {
		priority = "Low"
	}
	validPriorities := map[string]bool{"Low": true, "Medium": true, "High": true, "Critical": true}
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

	var assignedTo uuid.NullUUID
	var isAutoRouted bool

	vipRouting, err := cfg.DB.GetVIPRoutingForClient(ctx, user.ID)
	if err == nil {
		vipUser, errUser := cfg.DB.GetUserById(ctx, vipRouting.TechnicianID)
		if errUser == nil {
			if errLimit := cfg.checkUserLimit(ctx, vipUser); errLimit == nil {
				assignedTo = uuid.NullUUID{UUID: vipUser.ID, Valid: true}
				isAutoRouted = true
			}
		}
	}

	if !isAutoRouted {
		rules, err := cfg.DB.GetAllRoutingRules(ctx)
		if err == nil {
			for _, rule := range rules {
				if rule.Category == params.Category {
					if !rule.Subcategory.Valid || (dbSubcategory.Valid && rule.Subcategory.String == dbSubcategory.String) {
						targetUser, err := cfg.DB.GetUserById(ctx, rule.AssignedTo)
						if err == nil {
							if errLimit := cfg.checkUserLimit(ctx, targetUser); errLimit != nil {
								continue
							}
							assignedTo = uuid.NullUUID{UUID: rule.AssignedTo, Valid: true}
							isAutoRouted = true
							break
						}
					}
				}
			}
		}
	}

	ticket, err := cfg.DB.CreateTicket(ctx, database.CreateTicketParams{
		Title:       params.Title,
		Description: params.Description,
		UserID:      user.ID,
		Category:    params.Category,
		Subcategory: dbSubcategory,
		Priority:    priority,
		SlaDeadline: sql.NullTime{Time: deadline, Valid: true},
		AssignedTo:  assignedTo,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't create ticket", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_CREATED",
	})
	if errAudit != nil {
		cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", ticket.ID, "action", "TICKET_CREATED")

	}

	if isAutoRouted {
		_, errAudit2 := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
			TicketID: ticket.ID,
			UserID:   user.ID,
			Action:   "AUTO_ROUTED",
		})
		if errAudit2 != nil {
			cfg.Logger.Warn("Failed to create auto-routing audit log", "error", errAudit2, "ticket_id", ticket.ID, "action", "AUTO_ROUTED")
		}
	}

	if cfg.ActiveTicketsGauge != nil {
		cfg.ActiveTicketsGauge.Inc()
	}

	cfg.respondWithJSON(w, http.StatusCreated, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	limit := 25
	offset := 0

	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 {
		if l > 100 {
			l = 100
		}
		limit = l
	}
	if o, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && o >= 0 {
		offset = o
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var tickets []database.Ticket
	var err error

	switch {
	case getRoleLevel(user.Role) >= getRoleLevel("senior"):
		tickets, err = cfg.DB.GetAllTickets(ctx, database.GetAllTicketsParams{
			Limit:  int32(limit),
			Offset: int32(offset),
		})
	case getRoleLevel(user.Role) >= getRoleLevel("junior"):
		tickets, err = cfg.DB.GetTicketsForTechnician(ctx, database.GetTicketsForTechnicianParams{
			UserID: user.ID,
			Limit:  int32(limit),
			Offset: int32(offset),
		})
	default:
		tickets, err = cfg.DB.GetTicketsForUser(ctx, database.GetTicketsForUserParams{
			UserID: user.ID,
			Limit:  int32(limit),
			Offset: int32(offset),
		})
	}
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch tickets", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketsToTickets(tickets))
}

func (cfg *apiConfig) handlerTicketsAssign(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticketToAssign, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}
	if ticketToAssign.AssignedTo.Valid {
		cfg.respondWithError(w, r, http.StatusForbidden, "Ticket is already assigned. Use handover or force-assign.", nil)
		return
	}

	if err := cfg.checkUserLimit(ctx, user); err != nil {
		cfg.respondWithError(w, r, http.StatusForbidden, err.Error(), nil)
		return
	}

	ticket, err := cfg.DB.AssignTicket(ctx, database.AssignTicketParams{
		AssignedTo: uuid.NullUUID{UUID: user.ID, Valid: true},
		ID:         ticketID,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't assign ticket", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_ASSIGNED",
	})
	if errAudit != nil {
		cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", ticket.ID, "action", "TICKET_ASSIGNED")
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsSuspend(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.SuspendTicket(ctx, database.SuspendTicketParams{
		ID:         ticketID,
		AssignedTo: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusForbidden, "Cannot suspend this ticket. You might not be the assignee", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_SUSPENDED",
	})
	if errAudit != nil {
		cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", ticket.ID, "action", "TICKET_SUSPENDED")
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsUnassign(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	existing, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Ticket not found", err)
		return
	}

	newDeadline, err := cfg.deadlineAfterSuspend(ctx, existing, time.Now())
	if err != nil {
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
		cfg.respondWithError(w, r, http.StatusForbidden, "Cannot unassign. You might not be the assignee.", dbErr)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_UNASSIGNED",
	})
	if errAudit != nil {
		cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", ticket.ID, "action", "TICKET_UNASSIGNED")
	}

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
		cfg.respondWithError(w, r, http.StatusNotFound, "Target user not found", err)
		return
	}

	if err := cfg.checkUserLimit(ctx, targetUser); err != nil {
		cfg.respondWithError(w, r, http.StatusForbidden, err.Error(), nil)
		return
	}

	existing, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Ticket not found", err)
		return
	}

	newDeadline, err := cfg.deadlineAfterSuspend(ctx, existing, time.Now())
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't recalculate SLA deadline", err)
		return
	}

	ticket, err := cfg.DB.ForceAssignTicket(ctx, database.ForceAssignTicketParams{
		AssignedTo:  uuid.NullUUID{UUID: params.AssignedTo, Valid: true},
		ID:          ticketID,
		SlaDeadline: newDeadline,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't assign ticket", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_FORCE_ASSIGNED",
	})
	if errAudit != nil {
		cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", ticket.ID, "action", "TICKET_FORCE_ASSIGNED")
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsResume(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	existing, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Ticket not found", err)
		return
	}

	newDeadline, err := cfg.deadlineAfterSuspend(ctx, existing, time.Now())
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't recalculate SLA deadline", err)
		return
	}

	ticket, err := cfg.DB.ResumeTicket(ctx, database.ResumeTicketParams{
		ID:          ticketID,
		AssignedTo:  uuid.NullUUID{UUID: user.ID, Valid: true},
		SlaDeadline: newDeadline,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusForbidden, "Cannot resume this ticket. It might not be suspended or you are not the assignee", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_RESUMED",
	})
	if errAudit != nil {
		cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", ticket.ID, "action", "TICKET_RESUMED")
	}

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

	cfg.respondWithJSON(w, http.StatusOK, mlResponse)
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
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't get ticket", err)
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
		cfg.respondWithError(w, r, http.StatusForbidden, "Cannot resolve this ticket. It might be closed or you are not the assignee", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_RESOLVED",
	})
	if errAudit != nil {
		cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", ticket.ID, "action", "TICKET_RESOLVED")
	}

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

	ticket, err := cfg.DB.ClientApproveTicket(ctx, database.ClientApproveTicketParams{
		ID:     ticketID,
		UserID: user.ID,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusForbidden, "Cannot approve this ticket. You might not be the owner or it is not solved.", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_CLIENT_APPROVED",
	})
	if errAudit != nil {
		cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", ticket.ID, "action", "TICKET_CLIENT_APPROVED")
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}

func (cfg *apiConfig) handlerTicketsClose(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticketBefore, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Ticket not found", err)
		return
	}

	ticket, err := cfg.DB.CloseTicket(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Cannot close this ticket.", err)
		return
	}

	if ticketBefore.Status != "Solved" && ticketBefore.Status != "Client Approved" && ticketBefore.Status != "Closed" {
		if cfg.ActiveTicketsGauge != nil {
			cfg.ActiveTicketsGauge.Dec()
		}
	}

	_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
		TicketID: ticket.ID,
		UserID:   user.ID,
		Action:   "TICKET_CLOSED",
	})
	if errAudit != nil {
		cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", ticket.ID, "action", "TICKET_CLOSED")
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(ticket))
}
