package main

import (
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

func TestHandlerAuditLogsGet(t *testing.T) {
	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "client"}

	cases := []struct {
		name          string
		setupMocks    func(db *dbmock.MockQuerier)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name: "Success",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: testUser.ID,
				}, nil).Times(1)
				db.EXPECT().GetAuditLogsForTicket(gomock.Any(), ticketID).Return([]database.AuditLog{
					{
						ID:        uuid.New(),
						TicketID:  ticketID,
						Action:    "STATUS_CHANGE",
						UserID:    uuid.New(),
						CreatedAt: time.Now(),
					},
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resLogs []AuditLog
				if err := json.NewDecoder(rec.Body).Decode(&resLogs); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if len(resLogs) != 1 {
					t.Errorf("Expected 1 audit log, got %d", len(resLogs))
				}
				if resLogs[0].TicketID != ticketID || resLogs[0].Action != "STATUS_CHANGE" {
					t.Errorf("expected snake_case audit DTO, got %+v", resLogs[0])
				}
			},
		},
		{
			name: "DB Error",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: testUser.ID,
				}, nil).Times(1)
				db.EXPECT().GetAuditLogsForTicket(gomock.Any(), ticketID).Return(nil, errors.New("db error")).AnyTimes()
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

			req := httptest.NewRequest("GET", "/api/tickets/"+ticketID.String()+"/logs", nil)
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerAuditLogsGet(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
			tc.checkResponse(t, rec)
		})
	}
}
