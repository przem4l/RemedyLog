package main

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerRoutingRulesCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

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

	assignee, err := cfg.DB.GetUserById(ctx, params.AssignedTo)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Assignee not found", err)
		return
	}
	if !isStaffRole(assignee.Role) {
		cfg.respondWithError(w, r, http.StatusBadRequest, msgAssigneeNotStaff, nil)
		return
	}

	rule, err := cfg.DB.CreateRoutingRule(ctx, database.CreateRoutingRuleParams{
		ID:          uuid.New(),
		Category:    params.Category,
		Subcategory: dbSubcategory,
		AssignedTo:  params.AssignedTo,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't create routing rule", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusCreated, databaseRoutingRuleToRoutingRule(rule))
}

func (cfg *apiConfig) handlerRoutingRulesGet(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	rules, err := cfg.DB.GetAllRoutingRules(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch routing rules", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseRoutingRulesToRoutingRules(rules))
}

func (cfg *apiConfig) handlerRoutingRulesDelete(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, ok := cfg.parseUUIDParam(w, r, "id", "Invalid routing rule ID")
	if !ok {
		return
	}

	rows, err := cfg.DB.DeleteRoutingRule(ctx, id)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't delete routing rule", err)
		return
	}
	if rows == 0 {
		cfg.respondWithError(w, r, http.StatusNotFound, "Routing rule not found", sql.ErrNoRows)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
