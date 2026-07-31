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

func TestHandlerUpdateSLASetting(t *testing.T) {
	testUserSenior := database.User{ID: uuid.New(), Role: "senior"}

	cases := []struct {
		name          string
		user          database.User
		priorityParam string
		reqBody       interface{}
		setupMocks    func(db *database.MockQuerier)
		expectedCode  int
	}{
		{
			name:          "Invalid Priority Level",
			user:          testUserSenior,
			priorityParam: "invalid",
			reqBody:       map[string]int32{"deadline_hours": 12},
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
		},
		{
			name:          "Deadline Hours Less Than 1",
			user:          testUserSenior,
			priorityParam: "high",
			reqBody:       map[string]int32{"deadline_hours": 0},
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
		},
		{
			name:          "DB UpdateSLAHours Error",
			user:          testUserSenior,
			priorityParam: "high",
			reqBody:       map[string]int32{"deadline_hours": 4},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().UpdateSLAHours(gomock.Any(), database.UpdateSLAHoursParams{
					PriorityLevel: "high",
					DeadlineHours: 4,
				}).Return(database.SlaSetting{}, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name:          "DB UpdateUnassignedTicketSLAs Error",
			user:          testUserSenior,
			priorityParam: "critical",
			reqBody:       map[string]int32{"deadline_hours": 2},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().UpdateSLAHours(gomock.Any(), database.UpdateSLAHoursParams{
					PriorityLevel: "critical",
					DeadlineHours: 2,
				}).Return(database.SlaSetting{
					PriorityLevel: "critical",
					DeadlineHours: 2,
					UpdatedAt:     time.Now(),
				}, nil).Times(1)
				db.EXPECT().UpdateUnassignedTicketSLAs(gomock.Any(), database.UpdateUnassignedTicketSLAsParams{
					Hours:    2,
					Priority: "critical",
				}).Return(errors.New("recalc error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name:          "Success",
			user:          testUserSenior,
			priorityParam: "High", // case insensitive test
			reqBody:       map[string]int32{"deadline_hours": 4},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().UpdateSLAHours(gomock.Any(), database.UpdateSLAHoursParams{
					PriorityLevel: "high",
					DeadlineHours: 4,
				}).Return(database.SlaSetting{
					PriorityLevel: "high",
					DeadlineHours: 4,
					UpdatedAt:     time.Now(),
				}, nil).Times(1)
				db.EXPECT().UpdateUnassignedTicketSLAs(gomock.Any(), database.UpdateUnassignedTicketSLAsParams{
					Hours:    4,
					Priority: "high",
				}).Return(nil).Times(1)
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
			req := httptest.NewRequest("PUT", "/api/sla/"+tc.priorityParam, bytes.NewReader(bodyBytes))
			req.SetPathValue("priority", tc.priorityParam)
			rec := httptest.NewRecorder()

			cfg.handlerUpdateSLA(rec, req, tc.user)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
		})
	}
}
