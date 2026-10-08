package main

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/blob"
	"github.com/przem4l/remedylog/internal/database"
)

const trashRetention = 30 * 24 * time.Hour

func isActiveTicketStatus(status string) bool {
	return status != "Solved" && status != "Client Approved" && status != "Closed"
}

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
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't load VIP routing", err)
		return
	}
	if err == nil {
		vipUser, errUser := cfg.DB.GetUserById(ctx, vipRouting.TechnicianID)
		if errUser != nil && !errors.Is(errUser, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't load VIP technician", errUser)
			return
		}
		if errUser == nil {
			if errLimit := cfg.checkUserLimit(ctx, cfg.DB, vipUser); errLimit != nil {
				var limitErr *UserLimitError
				if !errors.As(errLimit, &limitErr) {
					cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't check VIP technician workload", errLimit)
					return
				}
			} else {
				assignedTo = uuid.NullUUID{UUID: vipUser.ID, Valid: true}
				isAutoRouted = true
			}
		}
	}

	if !isAutoRouted {
		rules, err := cfg.DB.GetAllRoutingRules(ctx)
		if err != nil {
			cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't load routing rules", err)
			return
		}
		for _, rule := range rules {
			if rule.Category != params.Category {
				continue
			}
			if !rule.Subcategory.Valid || (dbSubcategory.Valid && rule.Subcategory.String == dbSubcategory.String) {
				targetUser, err := cfg.DB.GetUserById(ctx, rule.AssignedTo)
				if err != nil {
					if errors.Is(err, sql.ErrNoRows) {
						continue
					}
					cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't load routing assignee", err)
					return
				}
				if errLimit := cfg.checkUserLimit(ctx, cfg.DB, targetUser); errLimit != nil {
					var limitErr *UserLimitError
					if !errors.As(errLimit, &limitErr) {
						cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't check routing assignee workload", errLimit)
						return
					}
					continue
				}
				assignedTo = uuid.NullUUID{UUID: rule.AssignedTo, Valid: true}
				isAutoRouted = true
				break
			}
		}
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

func (cfg *apiConfig) handlerTicketsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	query, ok := cfg.parseTicketListQuery(w, r, user)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var tickets []database.Ticket
	var err error

	switch {
	case getRoleLevel(user.Role) >= getRoleLevel("senior"):
		tickets, err = cfg.DB.GetAllTickets(ctx, database.GetAllTicketsParams{
			Limit:             query.Limit,
			Offset:            query.Offset,
			Q:                 query.Q,
			SearchDescription: query.SearchDescription,
			Assigned:          query.Assigned,
			AssigneeID:        query.AssigneeID,
			ViewerID:          query.ViewerID,
			OwnerID:           query.OwnerID,
			Suspended:         query.Suspended,
			Breached:          query.Breached,
			Sort:              query.Sort,
			Status:            query.Facets.Status,
			Priority:          query.Facets.Priority,
			Category:          query.Facets.Category,
		})
	case getRoleLevel(user.Role) >= getRoleLevel("junior"):
		tickets, err = cfg.DB.GetTicketsForTechnician(ctx, database.GetTicketsForTechnicianParams{
			UserID:            user.ID,
			Limit:             query.Limit,
			Offset:            query.Offset,
			Q:                 query.Q,
			SearchDescription: query.SearchDescription,
			Assigned:          query.Assigned,
			AssigneeID:        query.AssigneeID,
			ViewerID:          query.ViewerID,
			OwnerID:           query.OwnerID,
			Suspended:         query.Suspended,
			Breached:          query.Breached,
			Sort:              query.Sort,
			Status:            query.Facets.Status,
			Priority:          query.Facets.Priority,
			Category:          query.Facets.Category,
		})
	default:
		tickets, err = cfg.DB.GetTicketsForUser(ctx, database.GetTicketsForUserParams{
			UserID:            user.ID,
			Limit:             query.Limit,
			Offset:            query.Offset,
			Q:                 query.Q,
			SearchDescription: query.SearchDescription,
			Assigned:          query.Assigned,
			AssigneeID:        query.AssigneeID,
			ViewerID:          query.ViewerID,
			OwnerID:           query.OwnerID,
			Suspended:         query.Suspended,
			Breached:          query.Breached,
			Sort:              query.Sort,
			Status:            query.Facets.Status,
			Priority:          query.Facets.Priority,
			Category:          query.Facets.Category,
		})
	}
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch tickets", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketsToTickets(tickets))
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

func (cfg *apiConfig) handlerTicketsDelete(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Couldn't find ticket", err)
		return
	}
	if ticket.DeletedAt.Valid {
		cfg.respondWithError(w, r, http.StatusConflict, "Ticket is already in trash", nil)
		return
	}
	if !canDeleteTicket(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You cannot delete this ticket", nil)
		return
	}

	_, err = cfg.DB.SoftDeleteTicket(ctx, database.SoftDeleteTicketParams{
		ID:        ticketID,
		DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		cfg.respondForbiddenOrInternal(w, r, "Couldn't move ticket to trash", err)
		return
	}

	cfg.audit(ctx, ticket.ID, user.ID, "TICKET_TRASHED")

	if cfg.ActiveTicketsGauge != nil && isActiveTicketStatus(ticket.Status) {
		cfg.ActiveTicketsGauge.Dec()
	}

	w.WriteHeader(http.StatusNoContent)
}

func clampInt32(n int) int32 {
	if n < 0 {
		return 0
	}
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(n)
}

func parseTicketSearch(r *http.Request) (q string, searchDescription bool) {
	q = strings.TrimSpace(r.URL.Query().Get("q"))
	return q, utf8.RuneCountInString(q) >= 3
}

type ticketListQuery struct {
	Limit             int32
	Offset            int32
	Q                 string
	SearchDescription bool
	Assigned          string
	AssigneeID        uuid.NullUUID
	ViewerID          uuid.NullUUID
	OwnerID           uuid.NullUUID
	Suspended         bool
	Breached          bool
	Sort              string
	Facets            ticketFacets
}

func (cfg *apiConfig) parseTicketListQuery(w http.ResponseWriter, r *http.Request, user database.User) (ticketListQuery, bool) {
	limit, offset := parseTicketPage(r)
	q, searchDescription := parseTicketSearch(r)
	assigned, suspended, err := parseTicketQueueFilter(r)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), err)
		return ticketListQuery{}, false
	}
	breached := r.URL.Query().Get("breached") == "1"
	if assigned == "none" && getRoleLevel(user.Role) < getRoleLevel("junior") {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Inbox is not available", nil)
		return ticketListQuery{}, false
	}
	assignedKey := assigned
	assigneeID := uuid.NullUUID{}
	if assigned != "me" && assigned != "none" && assigned != "any" {
		if getRoleLevel(user.Role) < getRoleLevel("senior") {
			cfg.respondWithError(w, r, http.StatusForbidden, "Cannot list another technician's tickets", nil)
			return ticketListQuery{}, false
		}
		parsed, err := uuid.Parse(assigned)
		if err != nil {
			cfg.respondWithError(w, r, http.StatusBadRequest, "assigned must be me, none, any, or a user id", err)
			return ticketListQuery{}, false
		}
		assignedKey = "user"
		assigneeID = uuid.NullUUID{UUID: parsed, Valid: true}
	}
	ownerID := uuid.NullUUID{}
	if raw := strings.TrimSpace(r.URL.Query().Get("user_id")); raw != "" {
		if getRoleLevel(user.Role) < getRoleLevel("senior") {
			cfg.respondWithError(w, r, http.StatusForbidden, "Cannot list another user's tickets", nil)
			return ticketListQuery{}, false
		}
		parsed, err := uuid.Parse(raw)
		if err != nil {
			cfg.respondWithError(w, r, http.StatusBadRequest, "user_id must be a user id", err)
			return ticketListQuery{}, false
		}
		ownerID = uuid.NullUUID{UUID: parsed, Valid: true}
	}
	sort, err := parseTicketSort(r)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), err)
		return ticketListQuery{}, false
	}
	facets, err := parseTicketFacets(r)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), err)
		return ticketListQuery{}, false
	}
	return ticketListQuery{
		Limit:             limit,
		Offset:            offset,
		Q:                 q,
		SearchDescription: searchDescription,
		Assigned:          assignedKey,
		AssigneeID:        assigneeID,
		ViewerID:          uuid.NullUUID{UUID: user.ID, Valid: true},
		OwnerID:           ownerID,
		Suspended:         suspended,
		Breached:          breached,
		Sort:              sort,
		Facets:            facets,
	}, true
}

func parseTicketQueueFilter(r *http.Request) (assigned string, suspended bool, err error) {
	assigned = r.URL.Query().Get("assigned")
	if assigned == "" {
		assigned = "any"
	}
	switch assigned {
	case "me", "none", "any":
	default:
		if _, parseErr := uuid.Parse(assigned); parseErr != nil {
			return "", false, errors.New("assigned must be me, none, any, or a user id")
		}
	}
	return assigned, r.URL.Query().Get("suspended") == "1", nil
}

func parseTicketSort(r *http.Request) (string, error) {
	sort := r.URL.Query().Get("sort")
	if sort == "" {
		sort = "newest"
	}
	switch sort {
	case "newest", "sla", "priority", "updated", "purge":
		return sort, nil
	default:
		return "", errors.New("sort must be newest, sla, priority, updated, or purge")
	}
}

type ticketFacets struct {
	Status   string
	Priority string
	Category string
}

func parseTicketFacets(r *http.Request) (ticketFacets, error) {
	status := r.URL.Query().Get("status")
	if status != "" {
		switch status {
		case "Open", "Solved", "Client Approved", "Closed":
		default:
			return ticketFacets{}, errors.New("status must be Open, Solved, Client Approved, or Closed")
		}
	}
	priority := r.URL.Query().Get("priority")
	if priority != "" {
		switch priority {
		case "Low", "Medium", "High", "Critical":
		default:
			return ticketFacets{}, errors.New("priority must be Low, Medium, High, or Critical")
		}
	}
	category := r.URL.Query().Get("category")
	if category != "" {
		switch category {
		case "Hardware", "Software", "Network", "Other":
		default:
			return ticketFacets{}, errors.New("category must be Hardware, Software, Network, or Other")
		}
	}
	return ticketFacets{Status: status, Priority: priority, Category: category}, nil
}

func parseTicketPage(r *http.Request) (limit, offset int32) {
	limit = 25
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 {
		if l > 100 {
			l = 100
		}
		limit = clampInt32(l)
	}
	if o, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && o >= 0 {
		offset = clampInt32(o)
	}
	return limit, offset
}

func (cfg *apiConfig) handlerTicketsTrashList(w http.ResponseWriter, r *http.Request, user database.User) {
	query, ok := cfg.parseTicketListQuery(w, r, user)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var tickets []database.Ticket
	var err error
	if getRoleLevel(user.Role) >= roleLevelSenior {
		tickets, err = cfg.DB.GetAllDeletedTickets(ctx, database.GetAllDeletedTicketsParams{
			Limit:             query.Limit,
			Offset:            query.Offset,
			Q:                 query.Q,
			SearchDescription: query.SearchDescription,
			Assigned:          query.Assigned,
			ViewerID:          query.ViewerID,
			AssigneeID:        query.AssigneeID,
			Suspended:         query.Suspended,
			Status:            query.Facets.Status,
			Priority:          query.Facets.Priority,
			Category:          query.Facets.Category,
			Sort:              query.Sort,
		})
	} else {
		tickets, err = cfg.DB.GetDeletedTicketsForUser(ctx, database.GetDeletedTicketsForUserParams{
			UserID:            user.ID,
			Limit:             query.Limit,
			Offset:            query.Offset,
			Q:                 query.Q,
			SearchDescription: query.SearchDescription,
			Assigned:          query.Assigned,
			ViewerID:          query.ViewerID,
			AssigneeID:        query.AssigneeID,
			Suspended:         query.Suspended,
			Status:            query.Facets.Status,
			Priority:          query.Facets.Priority,
			Category:          query.Facets.Category,
			Sort:              query.Sort,
		})
	}
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch trash", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketsToTickets(tickets))
}

func (cfg *apiConfig) handlerTicketsRestore(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Couldn't find ticket", err)
		return
	}
	if !ticket.DeletedAt.Valid {
		cfg.respondWithError(w, r, http.StatusConflict, "Ticket is not in trash", nil)
		return
	}
	if !canDeleteTicket(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You cannot restore this ticket", nil)
		return
	}

	restored, err := cfg.DB.RestoreTicket(ctx, ticketID)
	if err != nil {
		cfg.respondForbiddenOrInternal(w, r, "Couldn't restore ticket", err)
		return
	}

	cfg.audit(ctx, restored.ID, user.ID, "TICKET_RESTORED")

	if cfg.ActiveTicketsGauge != nil && isActiveTicketStatus(restored.Status) {
		cfg.ActiveTicketsGauge.Inc()
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(restored))
}

func (cfg *apiConfig) handlerTicketsPermanentDelete(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Couldn't find ticket", err)
		return
	}
	if !ticket.DeletedAt.Valid {
		cfg.respondWithError(w, r, http.StatusConflict, "Move the ticket to trash before permanently deleting it", nil)
		return
	}
	if !canDeleteTicket(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You cannot delete this ticket", nil)
		return
	}

	if err := cfg.hardDeleteTicket(ctx, ticketID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find ticket", err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't permanently delete ticket", err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (cfg *apiConfig) hardDeleteTicket(ctx context.Context, ticketID uuid.UUID) error {
	attachments, err := cfg.DB.GetAttachmentsForTicket(ctx, ticketID)
	if err != nil {
		return err
	}
	rows, err := cfg.DB.DeleteTicket(ctx, ticketID)
	if err != nil {
		return err
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	cfg.removeTicketFiles(ctx, attachments)
	return nil
}

func (cfg *apiConfig) removeTicketFiles(ctx context.Context, attachments []database.TicketAttachment) {
	store := cfg.blobStore()
	for _, attachment := range attachments {
		key, pathErr := blob.ObjectKey(attachment.FileUrl)
		if pathErr != nil {
			continue
		}
		_ = store.Delete(ctx, key)
	}
}

func (cfg *apiConfig) runTrashPurgeLoop(ctx context.Context) {
	cfg.purgeExpiredTrash(ctx)
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cfg.purgeExpiredTrash(context.Background())
		}
	}
}

func (cfg *apiConfig) purgeExpiredTrash(ctx context.Context) {
	if cfg.DB == nil {
		return
	}
	cutoff := time.Now().Add(-trashRetention)
	expired, err := cfg.DB.ListExpiredDeletedTickets(ctx, sql.NullTime{Time: cutoff, Valid: true})
	if err != nil {
		if cfg.Logger != nil {
			cfg.Logger.Error("Couldn't list expired trash", "error", err)
		}
		return
	}
	for _, ticket := range expired {
		if err := cfg.hardDeleteTicket(ctx, ticket.ID); err != nil && cfg.Logger != nil {
			cfg.Logger.Error("Couldn't purge trashed ticket", "error", err, "ticket_id", ticket.ID)
		}
	}
}
