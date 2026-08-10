package main

import (
	"context"
	"net/http"
	"time"

	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerUpdateGlobalSetting(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	key := r.PathValue("key")
	if key == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Setting key is required", nil)
		return
	}

	type parameters struct {
		Value string `json:"value"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if params.Value == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Setting value is required", nil)
		return
	}

	setting, err := cfg.DB.UpdateGlobalSetting(ctx, database.UpdateGlobalSettingParams{
		Key:   key,
		Value: params.Value,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't update setting", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, setting)
}
