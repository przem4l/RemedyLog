package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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

	if strings.TrimSpace(params.Value) == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Setting value is required", nil)
		return
	}

	value, err := cfg.validateGlobalSetting(ctx, key, params.Value)
	if err != nil {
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
		Value: value,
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

// maxUploadSizeCap is the largest MAX_UPLOAD_SIZE_BYTES accepted (10 MiB).
const maxUploadSizeCap = 10 << 20

// validateGlobalSetting checks value for key and returns the normalized value
// to store (trimmed; MAX_UPLOAD_SIZE_BYTES in canonical decimal form).
func (cfg *apiConfig) validateGlobalSetting(ctx context.Context, key, value string) (string, error) {
	if _, ok := allowedSettingKeys[key]; !ok {
		return "", errUnknownSettingKey
	}
	if checkText(value, false) != nil {
		return "", fmt.Errorf("%w: value contains invalid characters", errInvalidSettingValue)
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("%w: setting value is required", errInvalidSettingValue)
	}
	if utf8.RuneCountInString(value) > maxSettingValueRunes {
		return "", fmt.Errorf("%w: value is too long (max %d characters)", errInvalidSettingValue, maxSettingValueRunes)
	}

	switch key {
	case settingMaxUploadSizeBytes:
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n < 1 || n > maxUploadSizeCap {
			return "", fmt.Errorf("%w: MAX_UPLOAD_SIZE_BYTES must be an integer between 1 and %d", errInvalidSettingValue, maxUploadSizeCap)
		}
		return strconv.FormatInt(n, 10), nil
	case sla.SettingStart, sla.SettingEnd, sla.SettingDays, sla.SettingTimezone:
		if err := cfg.validateBusinessHoursSetting(ctx, key, value); err != nil {
			return "", err
		}
		return value, nil
	default:
		return "", errUnknownSettingKey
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
	if key == sla.SettingTimezone {
		// Go loads zones from the API image's tzdata; analytics passes the
		// name to Postgres AT TIME ZONE, whose tzdata may lack legacy links
		// (US/Eastern, Poland) or read CET as a fixed offset.
		known, err := cfg.DB.TimezoneExists(ctx, value)
		if err != nil {
			return err
		}
		if !known {
			return fmt.Errorf("%w: %s: time zone %q is not known to the database, use an IANA name such as %s",
				errInvalidSettingValue, sla.SettingTimezone, value, sla.DefaultTimezone)
		}
	}
	return nil
}
