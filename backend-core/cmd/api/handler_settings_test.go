package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"github.com/przem4l/remedylog/internal/sla"
	"go.uber.org/mock/gomock"
)

func TestHandlerUpdateGlobalSetting(t *testing.T) {
	testUserSenior := database.User{ID: uuid.New(), Role: "senior"}

	cases := []struct {
		name         string
		user         database.User
		keyParam     string
		reqBody      interface{}
		setupMocks   func(db *dbmock.MockQuerier)
		expectedCode int
	}{
		{
			name:         "Empty Key",
			user:         testUserSenior,
			keyParam:     "",
			reqBody:      map[string]string{"value": "100"},
			setupMocks:   func(db *dbmock.MockQuerier) {},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:         "Empty Value",
			user:         testUserSenior,
			keyParam:     "MAX_UPLOAD_SIZE_BYTES",
			reqBody:      map[string]string{"value": ""},
			setupMocks:   func(db *dbmock.MockQuerier) {},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:         "Unknown Key",
			user:         testUserSenior,
			keyParam:     "not_a_real_setting",
			reqBody:      map[string]string{"value": "100"},
			setupMocks:   func(db *dbmock.MockQuerier) {},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:         "Invalid Upload Size",
			user:         testUserSenior,
			keyParam:     "MAX_UPLOAD_SIZE_BYTES",
			reqBody:      map[string]string{"value": "-1"},
			setupMocks:   func(db *dbmock.MockQuerier) {},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:     "Invalid Timezone",
			user:     testUserSenior,
			keyParam: sla.SettingTimezone,
			reqBody:  map[string]string{"value": "Not/AZone"},
			setupMocks: func(db *dbmock.MockQuerier) {
				expectDefaultBusinessHours(db)
			},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:     "Timezone lookup DB error does not write",
			user:     testUserSenior,
			keyParam: sla.SettingTimezone,
			reqBody:  map[string]string{"value": "America/New_York"},
			setupMocks: func(db *dbmock.MockQuerier) {
				expectDefaultBusinessHours(db)
				db.EXPECT().TimezoneExists(gomock.Any(), "America/New_York").Return(false, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name:     "DB Error",
			user:     testUserSenior,
			keyParam: "MAX_UPLOAD_SIZE_BYTES",
			reqBody:  map[string]string{"value": "10485760"},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().UpdateGlobalSetting(gomock.Any(), database.UpdateGlobalSettingParams{
					Key:   "MAX_UPLOAD_SIZE_BYTES",
					Value: "10485760",
				}).Return(database.GlobalSetting{}, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name:     "Success",
			user:     testUserSenior,
			keyParam: "MAX_UPLOAD_SIZE_BYTES",
			reqBody:  map[string]string{"value": "10485760"},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().UpdateGlobalSetting(gomock.Any(), database.UpdateGlobalSettingParams{
					Key:   "MAX_UPLOAD_SIZE_BYTES",
					Value: "10485760",
				}).Return(database.GlobalSetting{
					Key:       "MAX_UPLOAD_SIZE_BYTES",
					Value:     "10485760",
					UpdatedAt: time.Now(),
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name:     "Valid Business Hours Start",
			user:     testUserSenior,
			keyParam: sla.SettingStart,
			reqBody:  map[string]string{"value": "08:00"},
			setupMocks: func(db *dbmock.MockQuerier) {
				expectDefaultBusinessHours(db)
				db.EXPECT().UpdateGlobalSetting(gomock.Any(), database.UpdateGlobalSettingParams{
					Key:   sla.SettingStart,
					Value: "08:00",
				}).Return(database.GlobalSetting{
					Key:   sla.SettingStart,
					Value: "08:00",
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB}

			bodyBytes, _ := json.Marshal(tc.reqBody)
			req := httptest.NewRequest("PUT", "/api/settings/"+tc.keyParam, bytes.NewReader(bodyBytes))
			req.SetPathValue("key", tc.keyParam)
			rec := httptest.NewRecorder()

			cfg.handlerUpdateGlobalSetting(rec, req, tc.user)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
			if rec.Code == http.StatusOK {
				var setting GlobalSetting
				if err := json.NewDecoder(rec.Body).Decode(&setting); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if setting.Key == "" || setting.Value == "" {
					t.Errorf("expected snake_case setting DTO, got %+v", setting)
				}
			}
		})
	}
}

func TestHandlerGetGlobalSettings(t *testing.T) {
	testUserSenior := database.User{ID: uuid.New(), Role: "senior"}

	cases := []struct {
		name         string
		setupMocks   func(db *dbmock.MockQuerier)
		expectedCode int
		check        func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name: "DB Error",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetAllGlobalSettings(gomock.Any()).Return(nil, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name: "Success filters unknown keys",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetAllGlobalSettings(gomock.Any()).Return([]database.GlobalSetting{
					{Key: "MAX_UPLOAD_SIZE_BYTES", Value: "5242880", UpdatedAt: time.Now()},
					{Key: "not_editable", Value: "x", UpdatedAt: time.Now()},
					{Key: sla.SettingTimezone, Value: "Europe/Warsaw", UpdatedAt: time.Now()},
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			check: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var settings []GlobalSetting
				if err := json.NewDecoder(rec.Body).Decode(&settings); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if len(settings) != 2 {
					t.Fatalf("expected 2 settings, got %d", len(settings))
				}
				if settings[0].Key != "MAX_UPLOAD_SIZE_BYTES" {
					t.Errorf("expected allowlisted key, got %s", settings[0].Key)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB}

			req := httptest.NewRequest(http.MethodGet, "/api/settings", nil)
			rec := httptest.NewRecorder()
			cfg.handlerGetGlobalSettings(rec, req, testUserSenior)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
			if tc.check != nil {
				tc.check(t, rec)
			}
		})
	}
}
