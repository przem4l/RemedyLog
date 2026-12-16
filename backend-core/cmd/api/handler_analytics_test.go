package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"go.uber.org/mock/gomock"
)

func expectOverviewTrend(db *dbmock.MockQuerier) {
	db.EXPECT().GetGlobalSetting(gomock.Any(), gomock.Any()).Return("Europe/Warsaw", nil).AnyTimes()
	db.EXPECT().CountTicketsCreatedInRange(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	db.EXPECT().CountTicketsResolvedInRange(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	db.EXPECT().GetCategoryBottlenecks(gomock.Any(), gomock.Any()).Return([]database.GetCategoryBottlenecksRow{}, nil).AnyTimes()
}

func expectOverviewInbox(db *dbmock.MockQuerier, counts []database.GetInboxPriorityCountsRow) {
	db.EXPECT().GetInboxPriorityCounts(gomock.Any()).Return(counts, nil).AnyTimes()
	db.EXPECT().GetOldestInboxTickets(gomock.Any()).Return(nil, nil).AnyTimes()
}

func TestHandlerAnalyticsOverview(t *testing.T) {
	testUserSenior := database.User{ID: uuid.New(), Role: "senior"}
	testUserJunior := database.User{ID: uuid.New(), Role: "junior"}

	cases := []struct {
		name          string
		user          database.User
		query         string
		setupMocks    func(db *dbmock.MockQuerier)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name:  "Success (Senior) defaults to 14d",
			user:  testUserSenior,
			query: "",
			setupMocks: func(db *dbmock.MockQuerier) {
				expectOverviewTrend(db)
				expectOverviewInbox(db, []database.GetInboxPriorityCountsRow{
					{Priority: "High", TicketCount: 2},
					{Priority: "Low", TicketCount: 1},
				})
				db.EXPECT().GetTeamStats(gomock.Any()).Return(database.GetTeamStatsRow{TotalTickets: 100}, nil).AnyTimes()
				db.EXPECT().GetSLABreachRate(gomock.Any()).Return(database.GetSLABreachRateRow{BreachedCount: 5}, nil).AnyTimes()
				db.EXPECT().GetWorkloadDistribution(gomock.Any()).Return([]database.GetWorkloadDistributionRow{}, nil).AnyTimes()
				db.EXPECT().GetAssigneeSlaStats(gomock.Any()).Return([]database.GetAssigneeSlaStatsRow{
					{
						ID:            uuid.MustParse("11111111-1111-1111-1111-111111111111"),
						Email:         "junior@ghost.local",
						Cap:           3,
						ActiveTickets: 3,
						Breached:      1,
						AtRisk:        1,
						Paused:        0,
					},
				}, nil).AnyTimes()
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
				if stats["range"] != "14d" {
					t.Errorf("range %v", stats["range"])
				}
				created, _ := stats["created"].([]interface{})
				resolved, _ := stats["resolved"].([]interface{})
				if len(created) != 14 || len(resolved) != 14 {
					t.Errorf("14d series created=%d resolved=%d", len(created), len(resolved))
				}
				sla, _ := stats["sla_by_assignee"].([]interface{})
				if len(sla) != 1 {
					t.Errorf("sla_by_assignee n=%d", len(sla))
				}
				row, _ := sla[0].(map[string]interface{})
				if row["cap"].(float64) != 3 {
					t.Errorf("cap %v", row["cap"])
				}
				inbox, _ := stats["inbox"].(map[string]interface{})
				if inbox["total"].(float64) != 3 {
					t.Errorf("inbox.total %v", inbox["total"])
				}
			},
		},
		{
			name:  "7d has seven buckets",
			user:  testUserSenior,
			query: "range=7d",
			setupMocks: func(db *dbmock.MockQuerier) {
				expectOverviewTrend(db)
				expectOverviewInbox(db, nil)
				db.EXPECT().GetTeamStats(gomock.Any()).Return(database.GetTeamStatsRow{}, nil).AnyTimes()
				db.EXPECT().GetSLABreachRate(gomock.Any()).Return(database.GetSLABreachRateRow{}, nil).AnyTimes()
				db.EXPECT().GetWorkloadDistribution(gomock.Any()).Return(nil, nil).AnyTimes()
				db.EXPECT().GetAssigneeSlaStats(gomock.Any()).Return(nil, nil).AnyTimes()
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var stats map[string]interface{}
				if err := json.NewDecoder(rec.Body).Decode(&stats); err != nil {
					t.Fatalf("Failed to decode response: %v", err)
				}
				created, _ := stats["created"].([]interface{})
				if stats["range"] != "7d" || len(created) != 7 {
					t.Errorf("7d got range=%v n=%d", stats["range"], len(created))
				}
			},
		},
		{
			name:          "Invalid range is 400",
			user:          testUserSenior,
			query:         "range=nope",
			setupMocks:    func(db *dbmock.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:          "Forbidden (Junior)",
			user:          testUserJunior,
			query:         "",
			setupMocks:    func(db *dbmock.MockQuerier) {},
			expectedCode:  http.StatusForbidden,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "DB Error",
			user:  testUserSenior,
			query: "",
			setupMocks: func(db *dbmock.MockQuerier) {
				expectOverviewTrend(db)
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

			testDB := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB}

			path := "/api/analytics/overview"
			if tc.query != "" {
				path += "?" + tc.query
			}
			req := httptest.NewRequest("GET", path, nil)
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
		query         string
		setupMocks    func(db *dbmock.MockQuerier)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name: "Success (Senior) includes 14d trend",
			user: testUserSenior,
			setupMocks: func(db *dbmock.MockQuerier) {
				expectOverviewTrend(db)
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
				if stats["active_tickets"].(float64) != 10 {
					t.Errorf("Expected 10 assigned tickets, got %v", stats["active_tickets"])
				}
				if stats["range"] != "14d" {
					t.Errorf("range %v", stats["range"])
				}
				created, _ := stats["created"].([]interface{})
				if len(created) != 14 {
					t.Errorf("14d created=%d", len(created))
				}
				if _, ok := stats["bottlenecks"]; !ok {
					t.Error("expected bottlenecks")
				}
				if _, ok := stats["ActiveTickets"]; ok {
					t.Error("expected snake_case active_tickets, got ActiveTickets")
				}
			},
		},
		{
			name:  "7d has seven buckets",
			user:  testUserSenior,
			query: "range=7d",
			setupMocks: func(db *dbmock.MockQuerier) {
				expectOverviewTrend(db)
				db.EXPECT().GetTechnicianPerformance(gomock.Any(), gomock.Any()).Return(database.GetTechnicianPerformanceRow{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var stats map[string]interface{}
				if err := json.NewDecoder(rec.Body).Decode(&stats); err != nil {
					t.Fatalf("Failed to decode response: %v", err)
				}
				created, _ := stats["created"].([]interface{})
				if stats["range"] != "7d" || len(created) != 7 {
					t.Errorf("7d got range=%v n=%d", stats["range"], len(created))
				}
			},
		},
		{
			name:          "Invalid range is 400",
			user:          testUserSenior,
			query:         "range=nope",
			setupMocks:    func(db *dbmock.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name: "Self junior includes trend",
			user: database.User{ID: targetTechID, Role: "junior"},
			setupMocks: func(db *dbmock.MockQuerier) {
				expectOverviewTrend(db)
				db.EXPECT().GetTechnicianPerformance(gomock.Any(), gomock.Any()).Return(database.GetTechnicianPerformanceRow{
					ActiveTickets: 2,
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var stats map[string]interface{}
				if err := json.NewDecoder(rec.Body).Decode(&stats); err != nil {
					t.Fatalf("Failed to decode response: %v", err)
				}
				if stats["active_tickets"].(float64) != 2 {
					t.Errorf("active %v", stats["active_tickets"])
				}
			},
		},
		{
			name:          "Forbidden (Junior)",
			user:          testUserJunior,
			setupMocks:    func(db *dbmock.MockQuerier) {},
			expectedCode:  http.StatusForbidden,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name: "DB Error",
			user: testUserSenior,
			setupMocks: func(db *dbmock.MockQuerier) {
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

			testDB := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB}

			path := "/api/analytics/technician/" + targetTechID.String()
			if tc.query != "" {
				path += "?" + tc.query
			}
			req := httptest.NewRequest("GET", path, nil)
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
