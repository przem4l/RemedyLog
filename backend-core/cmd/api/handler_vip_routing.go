package main

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerVIPRoutingCreate(w http.ResponseWriter, r *http.Request, user database.User) {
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

	_, err := cfg.DB.GetUserById(r.Context(), params.ClientID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Client user not found", err)
		return
	}

	_, err = cfg.DB.GetUserById(r.Context(), params.TechnicianID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Technician user not found", err)
		return
	}

	vipRouting, err := cfg.DB.CreateVIPRouting(r.Context(), database.CreateVIPRoutingParams{
		ClientID:     params.ClientID,
		TechnicianID: params.TechnicianID,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't create VIP routing rule", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusCreated, vipRouting)
}

func (cfg *apiConfig) handlerVIPRoutingGetAll(w http.ResponseWriter, r *http.Request, user database.User) {
	routings, err := cfg.DB.GetAllVIPRoutings(r.Context())
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch VIP routings", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, routings)
}

func (cfg *apiConfig) handlerVIPRoutingDelete(w http.ResponseWriter, r *http.Request, user database.User) {
	id, ok := cfg.parseUUIDParam(w, r, "id", "Invalid VIP routing ID")
	if !ok {
		return
	}

	err := cfg.DB.DeleteVIPRouting(r.Context(), id)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't delete VIP routing", err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
