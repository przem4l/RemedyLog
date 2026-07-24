package main

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
)

type authedHandler func(http.ResponseWriter, *http.Request, database.User)

func (cfg *apiConfig) middlewareAuth(handler authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, err := auth.GetBearerToken(r.Header)
		if err != nil {
			cfg.respondWithError(w, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("couldn't find JWT: %w", err))
			return
		}

		userID, err := auth.ValidateJWT(token, cfg.JWTSecret)
		if err != nil {
			cfg.respondWithError(w, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("invalid or expired JWT: %w", err))
			return
		}

		user, err := cfg.DB.GetUserById(r.Context(), userID)
		if err != nil {
			cfg.respondWithError(w, http.StatusNotFound, "Couldn't get user", err)
			return
		}

		handler(w, r, user)
	}
}

func getRoleLevel(role string) int {
	switch role {
	case "admin":
		return 50
	case "senior":
		return 40
	case "mid":
		return 30
	case "junior":
		return 20
	case "client":
		return 10
	default:
		return 0
	}
}

func (cfg *apiConfig) middlewareRequireRole(requiredRole string, handler authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg.middlewareAuth(func(w http.ResponseWriter, r *http.Request, user database.User) {
			userLevel := getRoleLevel(user.Role)
			requiredLevel := getRoleLevel(requiredRole)
			if userLevel < requiredLevel {
				cfg.respondWithError(w, http.StatusForbidden, http.StatusText(http.StatusForbidden), errors.New("access denied: insufficient permissions"))
				return
			}

			handler(w, r, user)
		})(w, r)
	}
}

func hasTicketAccess(user database.User, ticket database.Ticket) bool {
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
