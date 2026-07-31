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
	"go.uber.org/mock/gomock"
)

func TestHandlerUpdateGlobalSetting(t *testing.T) {
	testUserSenior := database.User{ID: uuid.New(), Role: "senior"}

	cases := []struct {
		name         string
		user         database.User
		keyParam     string
		reqBody      interface{}
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name:         "Empty Key",
			user:         testUserSenior,
			keyParam:     "",
			reqBody:      map[string]string{"value": "100"},
			setupMocks:   func(db *database.MockQuerier) {},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:         "Empty Value",
			user:         testUserSenior,
			keyParam:     "MAX_UPLOAD_SIZE",
			reqBody:      map[string]string{"value": ""},
			setupMocks:   func(db *database.MockQuerier) {},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:     "DB Error",
			user:     testUserSenior,
			keyParam: "MAX_UPLOAD_SIZE",
			reqBody:  map[string]string{"value": "100"},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().UpdateGlobalSetting(gomock.Any(), database.UpdateGlobalSettingParams{
					Key:   "MAX_UPLOAD_SIZE",
					Value: "100",
				}).Return(database.GlobalSetting{}, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name:     "Success",
			user:     testUserSenior,
			keyParam: "MAX_UPLOAD_SIZE",
			reqBody:  map[string]string{"value": "10485760"},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().UpdateGlobalSetting(gomock.Any(), database.UpdateGlobalSettingParams{
					Key:   "MAX_UPLOAD_SIZE",
					Value: "10485760",
				}).Return(database.GlobalSetting{
					Key:       "MAX_UPLOAD_SIZE",
					Value:     "10485760",
					UpdatedAt: time.Now(),
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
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
		})
	}
}
