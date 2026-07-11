package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"go.uber.org/mock/gomock"
)

func TestHandlerHandoversCreate(t *testing.T) {
	testUser := database.User{
		ID:   uuid.New(),
		Role: "senior",
	}
	targetUserID := uuid.New()
	ticketID := uuid.New()

	cases := []struct {
		name         string
		reqBody      map[string]interface{}
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Success",
			reqBody: map[string]interface{}{
				"to_user": targetUserID.String(),
				"reason":  "I am going on vacation",
			},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:         ticketID,
					AssignedTo: uuid.NullUUID{UUID: testUser.ID, Valid: true},
				}, nil).Times(1)

				db.EXPECT().GetUserById(gomock.Any(), targetUserID).Return(database.User{
					ID:   targetUserID,
					Role: "junior",
				}, nil).Times(1)

				db.EXPECT().GetAllRoleLimits(gomock.Any()).Return([]database.RoleSetting{
					{RoleName: "junior", MaxConcurrentTickets: 3},
				}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(1), nil).Times(1)

				db.EXPECT().CreateHandover(gomock.Any(), gomock.Any()).Return(database.TicketHandover{
					ID:       uuid.New(),
					TicketID: ticketID,
					ToUser:   targetUserID,
					Status:   "Pending",
				}, nil).Times(1)
			},
			expectedCode: http.StatusCreated,
		},
		{
			name: "Fails Because Target User Limit Reached",
			reqBody: map[string]interface{}{
				"to_user": targetUserID.String(),
				"reason":  "Please take this",
			},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:         ticketID,
					AssignedTo: uuid.NullUUID{UUID: testUser.ID, Valid: true},
				}, nil).Times(1)

				db.EXPECT().GetUserById(gomock.Any(), targetUserID).Return(database.User{
					ID:   targetUserID,
					Role: "junior",
				}, nil).Times(1)

				db.EXPECT().GetAllRoleLimits(gomock.Any()).Return([]database.RoleSetting{
					{RoleName: "junior", MaxConcurrentTickets: 3},
				}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(3), nil).Times(1)
			},
			expectedCode: http.StatusBadRequest,
		},
		{
			name: "Fails Because Ticket Not Owned By User",
			reqBody: map[string]interface{}{
				"to_user": targetUserID.String(),
			},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:         ticketID,
					AssignedTo: uuid.NullUUID{UUID: uuid.New(), Valid: true},
				}, nil).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			db := database.NewMockQuerier(ctrl)
			tc.setupMocks(db)

			cfg := &apiConfig{DB: db}

			bodyBytes, _ := json.Marshal(tc.reqBody)
			req := httptest.NewRequest("POST", "/api/tickets/"+ticketID.String()+"/handover", bytes.NewReader(bodyBytes))
			req.SetPathValue("id", ticketID.String())

			rec := httptest.NewRecorder()
			cfg.handlerHandoversCreate(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}
