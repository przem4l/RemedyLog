package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/blob"
	"github.com/przem4l/remedylog/internal/database"
)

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

	if cfg.ActiveTicketsGauge != nil && !isTerminalTicketStatus(ticket.Status) {
		cfg.ActiveTicketsGauge.Dec()
	}

	w.WriteHeader(http.StatusNoContent)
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

	if cfg.ActiveTicketsGauge != nil && !isTerminalTicketStatus(restored.Status) {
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
