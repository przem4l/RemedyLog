package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"go.uber.org/mock/gomock"
)

func TestRoleLimitsUpdate(t *testing.T) {
	testUserAdmin := database.User{
		Role: "admin",
	}

	cases := []struct {
		name          string
		user          database.User
		roleParam     string
		reqBody       map[string]interface{}
		setupMocks    func(db *dbmock.MockQuerier)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name:      "Success (Admin)",
			user:      testUserAdmin,
			roleParam: "senior",
			reqBody: map[string]interface{}{
				"limit": 15,
			},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().UpdateRoleLimit(gomock.Any(), database.UpdateRoleLimitParams{
					RoleName:             "senior",
					MaxConcurrentTickets: 15,
				}).Return(database.RoleSetting{
					RoleName:             "senior",
					MaxConcurrentTickets: 15,
					UpdatedAt:            time.Now(),
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var setting RoleLimit
				if err := json.NewDecoder(rec.Body).Decode(&setting); err != nil {
					t.Fatalf("Failed to decode response: %v", err)
				}
				if setting.MaxConcurrentTickets != 15 {
					t.Errorf("Expected limit 15, got %d", setting.MaxConcurrentTickets)
				}
				if setting.RoleName != "senior" {
					t.Errorf("Expected role_name senior, got %s", setting.RoleName)
				}
			},
		},
		{
			name:      "Invalid Limit (Zero)",
			user:      testUserAdmin,
			roleParam: "mid",
			reqBody: map[string]interface{}{
				"limit": 0,
			},
			setupMocks:    func(db *dbmock.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:      "DB Error",
			user:      testUserAdmin,
			roleParam: "junior",
			reqBody: map[string]interface{}{
				"limit": 5,
			},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().UpdateRoleLimit(gomock.Any(), gomock.Any()).Return(database.RoleSetting{}, errors.New("db error")).Times(1)
			},
			expectedCode:  http.StatusInternalServerError,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			db := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(db)

			cfg := &apiConfig{DB: db}

			bodyBytes, _ := json.Marshal(tc.reqBody)
			req := httptest.NewRequest("PUT", "/api/role-limits/"+tc.roleParam, bytes.NewReader(bodyBytes))
			req.SetPathValue("role", tc.roleParam)

			rec := httptest.NewRecorder()
			cfg.handlerRoleLimitsUpdate(rec, req, tc.user)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}

			tc.checkResponse(t, rec)
		})
	}
}

func TestHandlerRoleLimitsGet(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	db := dbmock.NewMockQuerier(ctrl)
	db.EXPECT().GetAllRoleLimits(gomock.Any()).Return([]database.RoleSetting{
		{RoleName: "junior", MaxConcurrentTickets: 3},
	}, nil).Times(1)

	cfg := &apiConfig{DB: db}
	req := httptest.NewRequest(http.MethodGet, "/api/role-limits", nil)
	rec := httptest.NewRecorder()
	cfg.handlerRoleLimitsGet(rec, req, database.User{Role: "junior"})

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var limits []RoleLimit
	if err := json.NewDecoder(rec.Body).Decode(&limits); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(limits) != 1 || limits[0].MaxConcurrentTickets != 3 {
		t.Errorf("unexpected limits: %+v", limits)
	}
}
