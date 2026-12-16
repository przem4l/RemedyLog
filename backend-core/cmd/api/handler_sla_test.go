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
	"go.uber.org/mock/gomock"
)

func TestHandlerUpdateSLASetting(t *testing.T) {
	testUserSenior := database.User{ID: uuid.New(), Role: "senior"}

	cases := []struct {
		name          string
		user          database.User
		priorityParam string
		reqBody       interface{}
		setupMocks    func(db *dbmock.MockQuerier)
		expectedCode  int
	}{
		{
			name:          "Invalid Priority Level",
			user:          testUserSenior,
			priorityParam: "invalid",
			reqBody:       map[string]int32{"deadline_hours": 12},
			setupMocks:    func(db *dbmock.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
		},
		{
			name:          "Deadline Hours Less Than 1",
			user:          testUserSenior,
			priorityParam: "high",
			reqBody:       map[string]int32{"deadline_hours": 0},
			setupMocks:    func(db *dbmock.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
		},
		{
			name:          "DB UpdateSLAHours Error",
			user:          testUserSenior,
			priorityParam: "high",
			reqBody:       map[string]int32{"deadline_hours": 4},
			setupMocks: func(db *dbmock.MockQuerier) {
				expectDefaultBusinessHours(db)
				db.EXPECT().UpdateSLAHours(gomock.Any(), database.UpdateSLAHoursParams{
					PriorityLevel: "High",
					DeadlineHours: 4,
				}).Return(database.SlaSetting{}, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name:          "DB ListUnassignedActiveTicketsByPriority Error",
			user:          testUserSenior,
			priorityParam: "critical",
			reqBody:       map[string]int32{"deadline_hours": 2},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().UpdateSLAHours(gomock.Any(), database.UpdateSLAHoursParams{
					PriorityLevel: "Critical",
					DeadlineHours: 2,
				}).Return(database.SlaSetting{
					PriorityLevel: "Critical",
					DeadlineHours: 2,
					UpdatedAt:     time.Now(),
				}, nil).Times(1)
				expectDefaultBusinessHours(db)
				db.EXPECT().ListUnassignedActiveTicketsByPriority(gomock.Any(), "Critical").Return(nil, errors.New("recalc error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name:          "Success",
			user:          testUserSenior,
			priorityParam: "High",
			reqBody:       map[string]int32{"deadline_hours": 4},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().UpdateSLAHours(gomock.Any(), database.UpdateSLAHoursParams{
					PriorityLevel: "High",
					DeadlineHours: 4,
				}).Return(database.SlaSetting{
					PriorityLevel: "High",
					DeadlineHours: 4,
					UpdatedAt:     time.Now(),
				}, nil).Times(1)
				expectDefaultBusinessHours(db)
				db.EXPECT().ListUnassignedActiveTicketsByPriority(gomock.Any(), "High").Return([]database.Ticket{}, nil).Times(1)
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
			cfg := &apiConfig{DB: testDB, runTx: passthroughTx(testDB)}

			bodyBytes, _ := json.Marshal(tc.reqBody)
			req := httptest.NewRequest("PUT", "/api/sla/"+tc.priorityParam, bytes.NewReader(bodyBytes))
			req.SetPathValue("priority", tc.priorityParam)
			rec := httptest.NewRecorder()

			cfg.handlerUpdateSLA(rec, req, tc.user)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
			if rec.Code == http.StatusOK {
				var setting SLASetting
				if err := json.NewDecoder(rec.Body).Decode(&setting); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if setting.PriorityLevel != "High" || setting.DeadlineHours != 4 {
					t.Errorf("expected SLA DTO, got %+v", setting)
				}
			}
		})
	}
}

func TestHandlerGetSLASettings(t *testing.T) {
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
				db.EXPECT().GetAllSLASettings(gomock.Any()).Return(nil, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name: "Success",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetAllSLASettings(gomock.Any()).Return([]database.SlaSetting{
					{PriorityLevel: "Critical", DeadlineHours: 1, UpdatedAt: time.Now()},
					{PriorityLevel: "High", DeadlineHours: 4, UpdatedAt: time.Now()},
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			check: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var settings []SLASetting
				if err := json.NewDecoder(rec.Body).Decode(&settings); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if len(settings) != 2 || settings[0].PriorityLevel != "Critical" || settings[0].DeadlineHours != 1 {
					t.Errorf("unexpected SLA list: %+v", settings)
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

			req := httptest.NewRequest(http.MethodGet, "/api/sla", nil)
			rec := httptest.NewRecorder()
			cfg.handlerGetSLASettings(rec, req, testUserSenior)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
			if tc.check != nil {
				tc.check(t, rec)
			}
		})
	}
}
