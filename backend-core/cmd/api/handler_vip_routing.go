package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerVIPRoutingCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	type parameters struct {
		ClientID     uuid.UUID `json:"client_id"`
		TechnicianID uuid.UUID `json:"technician_id"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if params.ClientID == uuid.Nil || params.TechnicianID == uuid.Nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, "client_id and technician_id are required", nil)
		return
	}

	_, err := cfg.DB.GetUserById(ctx, params.ClientID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Client user not found", err)
		return
	}

	technician, err := cfg.DB.GetUserById(ctx, params.TechnicianID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Technician user not found", err)
		return
	}
	if !isStaffRole(technician.Role) {
		cfg.respondWithError(w, r, http.StatusBadRequest, msgAssigneeNotStaff, nil)
		return
	}

	vipRouting, err := cfg.DB.CreateVIPRouting(ctx, database.CreateVIPRoutingParams{
		ClientID:     params.ClientID,
		TechnicianID: params.TechnicianID,
	})
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == pqUniqueViolation {
			cfg.respondWithError(w, r, http.StatusConflict, "VIP routing already exists for this client", err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't create VIP routing rule", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusCreated, databaseVIPRoutingToVIPRouting(vipRouting))
}

func (cfg *apiConfig) handlerVIPRoutingGetAll(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	routings, err := cfg.DB.GetAllVIPRoutings(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch VIP routings", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseVIPRoutingsToVIPRoutings(routings))
}

func (cfg *apiConfig) handlerVIPRoutingDelete(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, ok := cfg.parseUUIDParam(w, r, "id", "Invalid VIP routing ID")
	if !ok {
		return
	}

	rows, err := cfg.DB.DeleteVIPRouting(ctx, id)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't delete VIP routing", err)
		return
	}
	if rows == 0 {
		cfg.respondWithError(w, r, http.StatusNotFound, "VIP routing not found", sql.ErrNoRows)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
