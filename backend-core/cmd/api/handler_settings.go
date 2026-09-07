package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/sla"
)

const settingMaxUploadSizeBytes = "MAX_UPLOAD_SIZE_BYTES"

var (
	errUnknownSettingKey   = errors.New("unknown setting key")
	errInvalidSettingValue = errors.New("invalid setting value")
)

var allowedSettingKeys = map[string]struct{}{
	settingMaxUploadSizeBytes: {},
	sla.SettingStart:          {},
	sla.SettingEnd:            {},
	sla.SettingDays:           {},
	sla.SettingTimezone:       {},
}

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

	if err := cfg.validateGlobalSetting(ctx, key, params.Value); err != nil {
		if errors.Is(err, errUnknownSettingKey) {
			cfg.respondWithError(w, r, http.StatusBadRequest, "Unknown setting key", err)
			return
		}
		if errors.Is(err, errInvalidSettingValue) {
			cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't validate setting", err)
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

	cfg.respondWithJSON(w, http.StatusOK, databaseGlobalSettingToGlobalSetting(setting))
}

func (cfg *apiConfig) handlerGetGlobalSettings(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	settings, err := cfg.DB.GetAllGlobalSettings(ctx)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch settings", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseGlobalSettingsToGlobalSettings(settings))
}

func (cfg *apiConfig) validateGlobalSetting(ctx context.Context, key, value string) error {
	if _, ok := allowedSettingKeys[key]; !ok {
		return errUnknownSettingKey
	}

	switch key {
	case settingMaxUploadSizeBytes:
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil || n <= 0 {
			return fmt.Errorf("%w: MAX_UPLOAD_SIZE_BYTES must be a positive integer", errInvalidSettingValue)
		}
		return nil
	case sla.SettingStart, sla.SettingEnd, sla.SettingDays, sla.SettingTimezone:
		return cfg.validateBusinessHoursSetting(ctx, key, value)
	default:
		return errUnknownSettingKey
	}
}

func (cfg *apiConfig) validateBusinessHoursSetting(ctx context.Context, key, value string) error {
	start, end, days, timezone, err := cfg.businessHoursValues(ctx)
	if err != nil {
		return err
	}

	switch key {
	case sla.SettingStart:
		start = value
	case sla.SettingEnd:
		end = value
	case sla.SettingDays:
		days = value
	case sla.SettingTimezone:
		timezone = value
	}

	if _, err := sla.ParseConfig(start, end, days, timezone); err != nil {
		return fmt.Errorf("%w: %s", errInvalidSettingValue, err.Error())
	}
	return nil
}
