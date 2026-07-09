package main

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerRoutingRulesCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	if user.Role != "senior" && user.Role != "admin" {
		respondWithError(w, http.StatusForbidden, "Access denied. Requires senior or admin role.", nil)
		return
	}

	type parameters struct {
		Keyword    string    `json:"keyword"`
		AssignedTo uuid.UUID `json:"assigned_to"`
	}

	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON", err)
		return
	}

	if params.Keyword == "" {
		respondWithError(w, http.StatusBadRequest, "Keyword cannot be empty", nil)
		return
	}

	rule, err := cfg.DB.CreateRoutingRule(r.Context(), database.CreateRoutingRuleParams{
		ID:         uuid.New(),
		Keyword:    params.Keyword,
		AssignedTo: params.AssignedTo,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't create routing rule", err)
		return
	}

	respondWithJSON(w, http.StatusCreated, rule)
}

func (cfg *apiConfig) handlerRoutingRulesGet(w http.ResponseWriter, r *http.Request, user database.User) {
	rules, err := cfg.DB.GetAllRoutingRules(r.Context())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't fetch routing rules", err)
		return
	}

	respondWithJSON(w, http.StatusOK, rules)
}
