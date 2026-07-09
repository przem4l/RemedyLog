package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"go.uber.org/mock/gomock"
)

func TestHandlerAnalyticsOverview(t *testing.T) {
	testUserSenior := database.User{ID: uuid.New(), Role: "senior"}
	testUserClient := database.User{ID: uuid.New(), Role: "client"}

	cases := []struct {
		name          string
		user          database.User
		setupMocks    func(db *database.MockQuerier)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name: "Success (Senior)",
			user: testUserSenior,
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTeamStats(gomock.Any()).Return(database.GetTeamStatsRow{TotalTickets: 100}, nil).AnyTimes()
				db.EXPECT().GetSLABreachRate(gomock.Any()).Return(database.GetSLABreachRateRow{BreachedCount: 5}, nil).AnyTimes()
				db.EXPECT().GetWorkloadDistribution(gomock.Any()).Return([]database.GetWorkloadDistributionRow{}, nil).AnyTimes()
				db.EXPECT().GetCategoryBottlenecks(gomock.Any()).Return([]database.GetCategoryBottlenecksRow{}, nil).AnyTimes()
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var stats map[string]interface{}
				if err := json.NewDecoder(rec.Body).Decode(&stats); err != nil {
					t.Fatalf("Failed to decode response: %v", err)
				}
				if stats["total_tickets"].(float64) != 100 {
					t.Errorf("Expected 100 total tickets from mock, got %v", stats["total_tickets"])
				}
			},
		},
		{
			name:          "Forbidden (Client)",
			user:          testUserClient,
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusForbidden,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name: "DB Error",
			user: testUserSenior,
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTeamStats(gomock.Any()).Return(database.GetTeamStatsRow{}, errors.New("db error")).AnyTimes()
			},
			expectedCode:  http.StatusInternalServerError,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB}

			req := httptest.NewRequest("GET", "/api/analytics/overview", nil)
			rec := httptest.NewRecorder()

			cfg.handlerAnalyticsOverview(rec, req, tc.user)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
			tc.checkResponse(t, rec)
		})
	}
}

func TestHandlerAnalyticsTechnician(t *testing.T) {
	testUserSenior := database.User{ID: uuid.New(), Role: "senior"}
	testUserJunior := database.User{ID: uuid.New(), Role: "junior"}
	targetTechID := uuid.New()

	cases := []struct {
		name          string
		user          database.User
		setupMocks    func(db *database.MockQuerier)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name: "Success (Senior)",
			user: testUserSenior,
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTechnicianPerformance(gomock.Any(), gomock.Any()).Return(database.GetTechnicianPerformanceRow{
					ActiveTickets: 10,
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var stats map[string]interface{}
				if err := json.NewDecoder(rec.Body).Decode(&stats); err != nil {
					t.Fatalf("Failed to decode response: %v", err)
				}
				if stats["ActiveTickets"].(float64) != 10 {
					t.Errorf("Expected 10 assigned tickets, got %v", stats["ActiveTickets"])
				}
			},
		},
		{
			name:          "Forbidden (Junior)",
			user:          testUserJunior,
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusForbidden,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name: "DB Error",
			user: testUserSenior,
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTechnicianPerformance(gomock.Any(), gomock.Any()).Return(database.GetTechnicianPerformanceRow{}, errors.New("db error")).AnyTimes()
			},
			expectedCode:  http.StatusInternalServerError,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB}

			req := httptest.NewRequest("GET", "/api/analytics/technician/"+targetTechID.String(), nil)
			req.SetPathValue("id", targetTechID.String())
			rec := httptest.NewRecorder()

			cfg.handlerAnalyticsTechnician(rec, req, tc.user)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
			tc.checkResponse(t, rec)
		})
	}
}
