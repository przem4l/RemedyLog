package main

import (
	"database/sql"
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
		Category    string    `json:"category"`
		Subcategory *string   `json:"subcategory"`
		AssignedTo  uuid.UUID `json:"assigned_to"`
	}

	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON", err)
		return
	}

	if params.Category == "" {
		respondWithError(w, http.StatusBadRequest, "Category cannot be empty", nil)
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
