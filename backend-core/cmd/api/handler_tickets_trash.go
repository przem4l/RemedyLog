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

	ticket, ok := cfg.loadVisibleTicket(w, r, ctx, user, ticketID)
	if !ok {
		return
	}
	if !canDeleteTicket(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You cannot delete this ticket", nil)
		return
	}
	if ticket.DeletedAt.Valid {
		cfg.respondWithError(w, r, http.StatusConflict, "Ticket is already in trash", nil)
		return
	}

	_, err := cfg.DB.SoftDeleteTicket(ctx, database.SoftDeleteTicketParams{
		ID:        ticketID,
		DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusConflict, "Ticket is already in trash", err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't move ticket to trash", err)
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

	ticket, ok := cfg.loadVisibleTicket(w, r, ctx, user, ticketID)
	if !ok {
		return
	}
	if !canDeleteTicket(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You cannot restore this ticket", nil)
		return
	}
	if !ticket.DeletedAt.Valid {
		cfg.respondWithError(w, r, http.StatusConflict, "Ticket is not in trash", nil)
		return
	}

	restored, unassigned, err := cfg.restoreTicketTx(ctx, ticketID)
	if err != nil {
		if errors.Is(err, errNotInTrash) {
			cfg.respondWithError(w, r, http.StatusConflict, "Ticket is not in trash", err)
			return
		}
		if errors.Is(err, errTicketChanged) {
			cfg.respondWithError(w, r, http.StatusConflict, msgTicketChanged, err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't restore ticket", err)
		return
	}

	cfg.audit(ctx, restored.ID, user.ID, "TICKET_RESTORED")
	if unassigned {
		cfg.audit(ctx, restored.ID, user.ID, "TICKET_UNASSIGNED")
	}

	if cfg.ActiveTicketsGauge != nil && !isTerminalTicketStatus(restored.Status) {
		cfg.ActiveTicketsGauge.Inc()
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseTicketToTicket(restored))
}

// errNotInTrash means the ticket left the trash (restored or purged) after the
// handler read it.
var errNotInTrash = errors.New("ticket is not in trash")

// restoreTicketTx takes a ticket out of the trash. A trashed ticket keeps its
// assignee but does not count toward the assignee's cap, so a non-terminal
// assigned ticket is checked under the assignee's row lock first: if the
// assignee is at cap, no longer staff, or gone, the ticket comes back
// unassigned, with suspension cleared and the SLA deadline recomputed in
// business time as unassign does. It reports whether it unassigned.
func (cfg *apiConfig) restoreTicketTx(ctx context.Context, ticketID uuid.UUID) (database.Ticket, bool, error) {
	var restored database.Ticket
	var unassigned bool
	err := cfg.withTx(ctx, func(q database.Querier) error {
		unassigned = false
		current, err := q.GetTicketById(ctx, ticketID)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotInTrash
		}
		if err != nil {
			return err
		}
		if current.AssignedTo.Valid && !isTerminalTicketStatus(current.Status) {
			// Checked before RestoreTicket: the active count skips trashed
			// rows, so it does not yet include this ticket.
			err := cfg.lockAndCheckUserLimit(ctx, q, database.User{ID: current.AssignedTo.UUID})
			switch {
			case err == nil:
			case isAssignmentRefusal(err), errors.Is(err, errLockedUserMissing):
				unassigned = true
			default:
				// Includes a missing role_settings row for a staff role: a
				// configuration fault, answered 500.
				return err
			}
		}
		restored, err = q.RestoreTicket(ctx, ticketID)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotInTrash
		}
		if err != nil {
			return err
		}
		// The cap decision was made for current; a restored row with another
		// assignee or terminal state would make it wrong.
		if restored.AssignedTo != current.AssignedTo || isTerminalTicketStatus(restored.Status) != isTerminalTicketStatus(current.Status) {
			return errTicketChanged
		}
		if !unassigned {
			return nil
		}
		newDeadline, err := cfg.deadlineAfterSuspend(ctx, restored, time.Now())
		if err != nil {
			return err
		}
		restored, err = q.UnassignTicketAdmin(ctx, database.UnassignTicketAdminParams{
			ID:                  ticketID,
			SlaDeadline:         newDeadline,
			ExpectedSuspendedAt: restored.SuspendedAt,
			ExpectedSlaDeadline: restored.SlaDeadline,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return errTicketChanged
		}
		return err
	})
	return restored, unassigned, err
}

func (cfg *apiConfig) handlerTicketsPermanentDelete(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, ok := cfg.loadVisibleTicket(w, r, ctx, user, ticketID)
	if !ok {
		return
	}
	if !canDeleteTicket(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You cannot delete this ticket", nil)
		return
	}
	if !ticket.DeletedAt.Valid {
		cfg.respondWithError(w, r, http.StatusConflict, "Move the ticket to trash before permanently deleting it", nil)
		return
	}

	if err := cfg.hardDeleteTicket(ctx, ticketID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// DeleteTicket only removes a trashed row: the ticket was
			// restored or purged in between.
			cfg.respondWithError(w, r, http.StatusConflict, "Ticket is no longer in trash", err)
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
