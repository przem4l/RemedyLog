package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
)

type authedHandler func(http.ResponseWriter, *http.Request, database.User)

func (cfg *apiConfig) middlewareAuth(handler authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, err := auth.GetBearerToken(r.Header)
		if err != nil {
			cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("couldn't find JWT: %w", err))
			return
		}

		userID, tokenVersion, err := auth.ValidateJWT(token, cfg.JWTSecret)
		if err != nil {
			cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("invalid or expired JWT: %w", err))
			return
		}

		// The user (and so the role) is read on every request: a role change
		// applies to tokens already issued. A password change or a reused
		// refresh token bumps token_version, which ends every access token
		// signed before it.
		// Only a missing user is 401: the SPA ends the session on 401, so a
		// database error is 500 and the client keeps its tokens.
		user, err := cfg.DB.GetUserById(r.Context(), userID)
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("couldn't get user: %w", err))
			return
		}
		if err != nil {
			cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't get user: %w", err))
			return
		}
		if tokenVersion != user.TokenVersion {
			cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("access token version %d, user has %d", tokenVersion, user.TokenVersion))
			return
		}

		if logCtx, ok := r.Context().Value(logContextKey).(*LogContext); ok {
			logCtx.UserID = user.ID
			logCtx.Username = user.Email
		}

		handler(w, r, user)
	}
}

const (
	roleLevelAdmin  = 50
	roleLevelSenior = 40
	roleLevelMid    = 30
	roleLevelJunior = 20
	roleLevelClient = 10
	roleLevelNone   = 0
)

func getRoleLevel(role string) int {
	switch role {
	case "admin":
		return roleLevelAdmin
	case "senior":
		return roleLevelSenior
	case "mid":
		return roleLevelMid
	case "junior":
		return roleLevelJunior
	case "client":
		return roleLevelClient
	default:
		return roleLevelNone
	}
}

// isStaffRole reports whether role may hold tickets: junior, mid, senior, or
// admin. It uses the same levels as middlewareRequireRole("junior", ...).
func isStaffRole(role string) bool {
	return getRoleLevel(role) >= roleLevelJunior
}

func (cfg *apiConfig) middlewareRequireRole(requiredRole string, handler authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg.middlewareAuth(func(w http.ResponseWriter, r *http.Request, user database.User) {
			userLevel := getRoleLevel(user.Role)
			requiredLevel := getRoleLevel(requiredRole)
			if userLevel < requiredLevel {
				cfg.respondWithError(w, r, http.StatusForbidden, http.StatusText(http.StatusForbidden), errors.New("access denied: insufficient permissions"))
				return
			}

			handler(w, r, user)
		})(w, r)
	}
}

func hasTicketAccess(user database.User, ticket database.Ticket) bool {
	if getRoleLevel(user.Role) >= getRoleLevel("junior") && !ticket.DeletedAt.Valid {
		return true
	}
	return canWorkTicket(user, ticket)
}

func canWorkTicket(user database.User, ticket database.Ticket) bool {
	if getRoleLevel(user.Role) >= getRoleLevel("senior") {
		return true
	}
	if ticket.UserID == user.ID {
		return true
	}
	if ticket.AssignedTo.Valid && ticket.AssignedTo.UUID == user.ID {
		return true
	}
	return false
}

func canDeleteTicket(user database.User, ticket database.Ticket) bool {
	if ticket.UserID == user.ID {
		return true
	}
	return getRoleLevel(user.Role) >= roleLevelSenior
}

// ticketVisible reports whether user may see ticket at all, by the same rule
// GET /api/tickets/{id} uses: a trashed ticket only for its owner or senior+,
// a live ticket for staff or for the owner or assignee.
func ticketVisible(user database.User, ticket database.Ticket) bool {
	if ticket.DeletedAt.Valid && !canDeleteTicket(user, ticket) {
		return false
	}
	return hasTicketAccess(user, ticket)
}

// loadVisibleTicket loads a ticket for a state-changing action. A missing
// ticket and a ticket the caller cannot see get the same 404, so the action
// endpoints do not reveal existence or state. Handlers check permission (403)
// and then state (409) on the returned row, in that order.
func (cfg *apiConfig) loadVisibleTicket(w http.ResponseWriter, r *http.Request, ctx context.Context, user database.User, ticketID uuid.UUID) (database.Ticket, bool) {
	ticket, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, msgTicketNotFound, err)
		return database.Ticket{}, false
	}
	if !ticketVisible(user, ticket) {
		cfg.respondWithError(w, r, http.StatusNotFound, msgTicketNotFound, sql.ErrNoRows)
		return database.Ticket{}, false
	}
	return ticket, true
}

const (
	msgTicketNotFound    = "Ticket not found"
	msgTicketInTrash     = "Restore the ticket from trash first"
	msgTicketChanged     = "Ticket changed meanwhile. Reload and try again."
	msgTicketTerminal    = "Ticket is already resolved or closed"
	msgNotTicketAssignee = "You are not the assignee of this ticket"
)

// errTicketChanged means a compare-and-set inside a transaction missed
// because the ticket changed after it was read; handlers answer 409
// msgTicketChanged.
var errTicketChanged = errors.New("ticket changed meanwhile")

const msgTicketReadNotFound = "Couldn't find ticket"

// loadTicketWithAccess loads a ticket for a read (ticket, comments,
// attachments, audit log) and for the thread writes. A missing ticket and a
// ticket the caller cannot see (ticketVisible) get the same 404 and body, so
// a client cannot probe which ticket IDs exist.
func (cfg *apiConfig) loadTicketWithAccess(w http.ResponseWriter, r *http.Request, ctx context.Context, user database.User, ticketID uuid.UUID) (database.Ticket, bool) {
	ticket, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, msgTicketReadNotFound, err)
		return database.Ticket{}, false
	}
	if !ticketVisible(user, ticket) {
		cfg.respondWithError(w, r, http.StatusNotFound, msgTicketReadNotFound, sql.ErrNoRows)
		return database.Ticket{}, false
	}
	return ticket, true
}

func (cfg *apiConfig) loadActiveTicketWithAccess(w http.ResponseWriter, r *http.Request, ctx context.Context, user database.User, ticketID uuid.UUID) (database.Ticket, bool) {
	ticket, ok := cfg.loadTicketWithAccess(w, r, ctx, user, ticketID)
	if !ok {
		return database.Ticket{}, false
	}
	if ticket.DeletedAt.Valid {
		cfg.respondWithError(w, r, http.StatusConflict, "Restore the ticket from trash first", nil)
		return database.Ticket{}, false
	}
	if !canWorkTicket(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "Assign this ticket before commenting or attaching files", nil)
		return database.Ticket{}, false
	}
	return ticket, true
}
