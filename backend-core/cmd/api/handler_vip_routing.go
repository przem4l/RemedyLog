package main

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerVIPRoutingCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	type parameters struct {
		ClientID     uuid.UUID `json:"client_id"`
		TechnicianID uuid.UUID `json:"technician_id"`
	}

	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON payload", err)
		return
	}

	vipRouting, err := cfg.DB.CreateVIPRouting(r.Context(), database.CreateVIPRoutingParams{
		ClientID:     params.ClientID,
		TechnicianID: params.TechnicianID,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't create VIP routing rule", err)
		return
	}

	respondWithJSON(w, http.StatusCreated, vipRouting)
}

func (cfg *apiConfig) handlerVIPRoutingGetAll(w http.ResponseWriter, r *http.Request, user database.User) {
	routings, err := cfg.DB.GetAllVIPRoutings(r.Context())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch VIP routings", err)
		return
	}

	respondWithJSON(w, http.StatusOK, routings)
}

func (cfg *apiConfig) handlerVIPRoutingDelete(w http.ResponseWriter, r *http.Request, user database.User) {
	id, ok := parseUUIDParam(w, r, "id", "Invalid VIP routing ID")
	if !ok {
		return
	}

	err := cfg.DB.DeleteVIPRouting(r.Context(), id)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't delete VIP routing", err)
		return
	}

	respondWithJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
