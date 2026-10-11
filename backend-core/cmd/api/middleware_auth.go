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

		userID, err := auth.ValidateJWT(token, cfg.JWTSecret)
		if err != nil {
			cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("invalid or expired JWT: %w", err))
			return
		}

		user, err := cfg.DB.GetUserById(r.Context(), userID)
		if err != nil {
			cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("couldn't get user: %w", err))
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

func (cfg *apiConfig) loadTicketWithAccess(w http.ResponseWriter, r *http.Request, ctx context.Context, user database.User, ticketID uuid.UUID) (database.Ticket, bool) {
	ticket, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Couldn't find ticket", err)
		return database.Ticket{}, false
	}
	if ticket.DeletedAt.Valid && !canDeleteTicket(user, ticket) {
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find ticket", sql.ErrNoRows)
		return database.Ticket{}, false
	}
	if !hasTicketAccess(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You don't have access to this ticket", nil)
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
