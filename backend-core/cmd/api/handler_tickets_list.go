package main

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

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

func clampInt32(n int) int32 {
	if n < 0 {
		return 0
	}
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(n)
}

var errSearchQueryInvalid = errors.New("q contains invalid characters")
var errSearchQueryTooLong = errors.New("q is too long (max 200 characters)")

func parseTicketSearch(r *http.Request) (q string, searchDescription bool, err error) {
	q = strings.TrimSpace(r.URL.Query().Get("q"))
	if checkText(q, false) != nil {
		return "", false, errSearchQueryInvalid
	}
	n := utf8.RuneCountInString(q)
	if n > maxSearchQueryRunes {
		return "", false, errSearchQueryTooLong
	}
	return q, n >= 3, nil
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
	q, searchDescription, err := parseTicketSearch(r)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), err)
		return ticketListQuery{}, false
	}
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
		case ticketStatusOpen, ticketStatusSolved, ticketStatusClientApproved, ticketStatusClosed:
		default:
			return ticketFacets{}, errors.New("status must be Open, Solved, Client Approved, or Closed")
		}
	}
	priority := r.URL.Query().Get("priority")
	if priority != "" {
		switch priority {
		case ticketPriorityLow, ticketPriorityMedium, ticketPriorityHigh, ticketPriorityCritical:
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
