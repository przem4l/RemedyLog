package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
)

func (cfg *apiConfig) respondWithError(w http.ResponseWriter, r *http.Request, code int, msg string, err error) {
	if r != nil {
		if logCtx, ok := r.Context().Value(logContextKey).(*LogContext); ok {
			logCtx.Error = err
		}
	}

	type errorResponse struct {
		Error string `json:"error"`
	}
	cfg.respondWithJSON(w, code, errorResponse{
		Error: msg,
	})
}

func (cfg *apiConfig) respondNotFoundOrInternal(w http.ResponseWriter, r *http.Request, notFoundMsg string, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		cfg.respondWithError(w, r, http.StatusNotFound, notFoundMsg, err)
		return
	}
	cfg.respondWithError(w, r, http.StatusInternalServerError, "Something went wrong on our end", err)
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
		cfg.respondWithError(w, r, http.StatusBadRequest, errMsg, err)
		return uuid.Nil, false
	}

	return id, true
}

var errTrailingJSON = errors.New("trailing data after JSON value")

func (cfg *apiConfig) decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	maxBytes := 1_048_576
	r.Body = http.MaxBytesReader(w, r.Body, int64(maxBytes))

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			cfg.respondWithError(w, r, http.StatusRequestEntityTooLarge, "Payload is too large. Max size is 1MB", err)
			return err
		}
		cfg.respondWithError(w, r, http.StatusBadRequest, "Invalid JSON payload", err)
		return err
	}

	// The body must hold exactly one JSON value: a second object or any
	// trailing bytes other than whitespace are refused.
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			cfg.respondWithError(w, r, http.StatusRequestEntityTooLarge, "Payload is too large. Max size is 1MB", err)
			return err
		}
		if err == nil {
			err = errTrailingJSON
		}
		cfg.respondWithError(w, r, http.StatusBadRequest, "Request body must contain a single JSON object", err)
		return err
	}

	return nil
}
