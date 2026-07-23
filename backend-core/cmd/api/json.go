package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
)

func (cfg *apiConfig) respondWithError(w http.ResponseWriter, code int, msg string, err error) {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	if err != nil {
		logger.Error("Error processing request", "error", err)
	}
	if code > 499 {
		logger.Error("Responding with 5XX error", "msg", msg)
	}
	type errorResponse struct {
		Error string `json:"error"`
	}
	cfg.respondWithJSON(w, code, errorResponse{
		Error: msg,
	})
}

func (cfg *apiConfig) respondWithJSON(w http.ResponseWriter, code int, payload any) {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	w.Header().Set("Content-Type", "application/json")
	dat, err := json.Marshal(payload)
	if err != nil {
		logger.Error("Error marshalling JSON", "error", err)
		w.WriteHeader(500)
		return
	}
	w.WriteHeader(code)
	_, _ = w.Write(dat)
}

func (cfg *apiConfig) parseUUIDParam(w http.ResponseWriter, r *http.Request, paramName string, errMsg string) (uuid.UUID, bool) {
	idStr := r.PathValue(paramName)
	id, err := uuid.Parse(idStr)

	if err != nil {
		cfg.respondWithError(w, http.StatusBadRequest, errMsg, err)
		return uuid.Nil, false
	}

	return id, true
}

func (cfg *apiConfig) decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	maxBytes := 1_048_576
	r.Body = http.MaxBytesReader(w, r.Body, int64(maxBytes))

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			cfg.respondWithError(w, http.StatusRequestEntityTooLarge, "Payload is too large. Max size is 1MB", err)
			return err
		}
		cfg.respondWithError(w, http.StatusBadRequest, "Invalid JSON payload", err)
		return err
	}

	return nil
}
