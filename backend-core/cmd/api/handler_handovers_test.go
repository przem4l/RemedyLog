package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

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

				db.EXPECT().GetRoleLimitByRole(gomock.Any(), gomock.Any()).Return(database.RoleSetting{
					MaxConcurrentTickets: 3,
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

				db.EXPECT().GetRoleLimitByRole(gomock.Any(), gomock.Any()).Return(database.RoleSetting{
					MaxConcurrentTickets: 3,
				}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(3), nil).Times(1)
			},
			expectedCode: http.StatusBadRequest,
		},
		{
			name: "Fails Closed When Role Limit Lookup Errors",
			reqBody: map[string]interface{}{
				"to_user": targetUserID.String(),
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

				db.EXPECT().GetRoleLimitByRole(gomock.Any(), gomock.Any()).Return(database.RoleSetting{}, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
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

func TestHandlerHandoversRespond(t *testing.T) {
	toUser := database.User{ID: uuid.New(), Role: "junior"}
	handoverID := uuid.New()
	ticketID := uuid.New()
	pending := database.TicketHandover{
		ID:       handoverID,
		TicketID: ticketID,
		ToUser:   toUser.ID,
		Status:   "Pending",
	}

	cases := []struct {
		name         string
		reqBody      map[string]string
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name:    "Accept Clears Suspend",
			reqBody: map[string]string{"status": "Accepted"},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetHandover(gomock.Any(), handoverID).Return(pending, nil).Times(1)
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 3}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).Times(1)
				db.EXPECT().UpdateHandoverStatus(gomock.Any(), database.UpdateHandoverStatusParams{
					ID:     handoverID,
					Status: "Accepted",
				}).Return(database.TicketHandover{ID: handoverID, Status: "Accepted"}, nil).Times(1)
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:          ticketID,
					IsSuspended: true,
					SuspendedAt: sql.NullTime{Time: time.Now().Add(-2 * time.Hour), Valid: true},
					SlaDeadline: sql.NullTime{Time: time.Now().Add(2 * time.Hour), Valid: true},
				}, nil).Times(1)
				expectDefaultBusinessHours(db)
				db.EXPECT().ForceAssignTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{ID: ticketID}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name:    "Accept Not Pending",
			reqBody: map[string]string{"status": "Accepted"},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetHandover(gomock.Any(), handoverID).Return(pending, nil).Times(1)
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 3}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).Times(1)
				db.EXPECT().UpdateHandoverStatus(gomock.Any(), gomock.Any()).Return(database.TicketHandover{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusConflict,
		},
		{
			name:    "Reject",
			reqBody: map[string]string{"status": "Rejected"},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetHandover(gomock.Any(), handoverID).Return(pending, nil).Times(1)
				db.EXPECT().UpdateHandoverStatus(gomock.Any(), database.UpdateHandoverStatusParams{
					ID:     handoverID,
					Status: "Rejected",
				}).Return(database.TicketHandover{ID: handoverID, Status: "Rejected"}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			db := database.NewMockQuerier(ctrl)
			tc.setupMocks(db)
			cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			bodyBytes, _ := json.Marshal(tc.reqBody)
			req := httptest.NewRequest("POST", "/api/handovers/"+handoverID.String()+"/respond", bytes.NewReader(bodyBytes))
			req.SetPathValue("id", handoverID.String())
			rec := httptest.NewRecorder()

			cfg.handlerHandoversRespond(rec, req, toUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
		})
	}
}
