package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"go.uber.org/mock/gomock"
)

func TestHandlerAnalyticsOverview_Forbidden(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	cfg := &apiConfig{DB: testDB}

	req := httptest.NewRequest("GET", "/api/analytics/overview", nil)
	rec := httptest.NewRecorder()

	testUser := database.User{ID: uuid.New(), Role: "client"}
	cfg.handlerAnalyticsOverview(rec, req, testUser)

	if rec.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 Forbidden, got %d", rec.Code)
	}
}

func TestHandlerAnalyticsOverview_Success(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	cfg := &apiConfig{DB: testDB}

	testDB.EXPECT().GetTeamStats(gomock.Any()).Return(database.GetTeamStatsRow{TotalTickets: 100}, nil)
	testDB.EXPECT().GetSLABreachRate(gomock.Any()).Return(database.GetSLABreachRateRow{BreachedCount: 5}, nil)
	testDB.EXPECT().GetWorkloadDistribution(gomock.Any()).Return([]database.GetWorkloadDistributionRow{}, nil)
	testDB.EXPECT().GetCategoryBottlenecks(gomock.Any()).Return([]database.GetCategoryBottlenecksRow{}, nil)

	req := httptest.NewRequest("GET", "/api/analytics/overview", nil)
	rec := httptest.NewRecorder()

	testUser := database.User{ID: uuid.New(), Role: "senior"}
	cfg.handlerAnalyticsOverview(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d", rec.Code)
	}

	var stats map[string]interface{}
	if err := json.NewDecoder(rec.Body).Decode(&stats); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if stats["total_tickets"].(float64) != 100 {
		t.Errorf("Expected 100 total tickets from mock, got %v", stats["total_tickets"])
	}
}

func TestHandlerAnalyticsTechnician_Forbidden(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	cfg := &apiConfig{DB: testDB}

	targetTechID := uuid.New()
	req := httptest.NewRequest("GET", "/api/analytics/technician/"+targetTechID.String(), nil)
	req.SetPathValue("id", targetTechID.String())
	rec := httptest.NewRecorder()

	testUser := database.User{ID: uuid.New(), Role: "junior"}
	cfg.handlerAnalyticsTechnician(rec, req, testUser)

	if rec.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 Forbidden, got %d", rec.Code)
	}
}
