package main

import (
	"database/sql"
	"net/http"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerRoutingRulesCreate(w http.ResponseWriter, r *http.Request, user database.User) {

	type parameters struct {
		Category    string    `json:"category"`
		Subcategory *string   `json:"subcategory"`
		AssignedTo  uuid.UUID `json:"assigned_to"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if params.Category == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Category cannot be empty", nil)
		return
	}

	var dbSubcategory sql.NullString
	if params.Subcategory != nil && *params.Subcategory != "" {
		dbSubcategory = sql.NullString{
			String: *params.Subcategory,
			Valid:  true,
		}
	}

	rule, err := cfg.DB.CreateRoutingRule(r.Context(), database.CreateRoutingRuleParams{
		ID:          uuid.New(),
		Category:    params.Category,
		Subcategory: dbSubcategory,
		AssignedTo:  params.AssignedTo,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't create routing rule", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusCreated, rule)
}

func (cfg *apiConfig) handlerRoutingRulesGet(w http.ResponseWriter, r *http.Request, user database.User) {
	rules, err := cfg.DB.GetAllRoutingRules(r.Context())
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch routing rules", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, rules)
}
