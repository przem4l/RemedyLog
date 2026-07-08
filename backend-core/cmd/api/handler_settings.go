package main

import (
	"encoding/json"
	"net/http"

	"github.com/przem4l/remedylog/internal/database"
)

type parametersUpdateSetting struct {
	Value string `json:"value"`
}

func (cfg *apiConfig) handlerUpdateGlobalSetting(w http.ResponseWriter, r *http.Request, user database.User) {
	key := r.PathValue("key")
	if key == "" {
		respondWithError(w, http.StatusBadRequest, "Setting key is required", nil)
		return
	}

	decoder := json.NewDecoder(r.Body)
	params := parametersUpdateSetting{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid JSON payload", err)
		return
	}

	setting, err := cfg.DB.UpdateGlobalSetting(r.Context(), database.UpdateGlobalSettingParams{
		Key:   key,
		Value: params.Value,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't update setting", err)
		return
	}

	respondWithJSON(w, http.StatusOK, setting)
}
