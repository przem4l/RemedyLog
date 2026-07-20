package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
)

func respondWithError(w http.ResponseWriter, code int, msg string, err error) {
	if err != nil {
		slog.Error("Error processing request", "error", err)
	}
	if code > 499 {
		slog.Error("Responding with 5XX error", "msg", msg)
	}
	type errorResponse struct {
		Error string `json:"error"`
	}
	respondWithJSON(w, code, errorResponse{
		Error: msg,
	})
}

func respondWithJSON(w http.ResponseWriter, code int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	dat, err := json.Marshal(payload)
	if err != nil {
		slog.Error("Error marshalling JSON", "error", err)
		w.WriteHeader(500)
		return
	}
	w.WriteHeader(code)
	_, _ = w.Write(dat)
}

func parseUUIDParam(w http.ResponseWriter, r *http.Request, paramName string, errMsg string) (uuid.UUID, bool) {
	idStr := r.PathValue(paramName)
	id, err := uuid.Parse(idStr)

	if err != nil {
		respondWithError(w, http.StatusBadRequest, errMsg, err)
		return uuid.Nil, false
	}

	return id, true
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst interface{}) error {
	maxBytes := 1_048_576
	r.Body = http.MaxBytesReader(w, r.Body, int64(maxBytes))

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			respondWithError(w, http.StatusRequestEntityTooLarge, "Payload is too large. Max size is 1MB", err)
			return err
		}
		respondWithError(w, http.StatusBadRequest, "Invalid JSON payload", err)
		return err
	}

	return nil
}
