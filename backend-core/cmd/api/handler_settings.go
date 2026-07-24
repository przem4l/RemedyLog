package main

import (
	"net/http"

	"github.com/przem4l/remedylog/internal/database"
)

type parametersUpdateSetting struct {
	Value string `json:"value"`
}

func (cfg *apiConfig) handlerUpdateGlobalSetting(w http.ResponseWriter, r *http.Request, user database.User) {
	key := r.PathValue("key")
	if key == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Setting key is required", nil)
		return
	}

	params := parametersUpdateSetting{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if params.Value == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Setting value is required", nil)
		return
	}

	setting, err := cfg.DB.UpdateGlobalSetting(r.Context(), database.UpdateGlobalSettingParams{
		Key:   key,
		Value: params.Value,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't update setting", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, setting)
}
