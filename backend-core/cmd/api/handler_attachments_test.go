package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"go.uber.org/mock/gomock"
)

func TestHandlerAttachmentsGet(t *testing.T) {
	ticketID := uuid.New()
	userID := uuid.New()
	testUserClient := database.User{ID: userID, Role: "client"}

	cases := []struct {
		name          string
		user          database.User
		ticketIDParam string
		setupMocks    func(db *database.MockQuerier)
		expectedCode  int
	}{
		{
			name:          "Invalid Ticket UUID",
			user:          testUserClient,
			ticketIDParam: "invalid-uuid",
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
		},
		{
			name:          "Ticket Not Found",
			user:          testUserClient,
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, errors.New("not found")).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name:          "Forbidden (No Access)",
			user:          testUserClient,
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: uuid.New(), // different user
				}, nil).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
		{
			name:          "Success",
			user:          testUserClient,
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: userID,
				}, nil).Times(1)
				db.EXPECT().GetAttachmentsForTicket(gomock.Any(), ticketID).Return([]database.TicketAttachment{
					{
						ID:        uuid.New(),
						TicketID:  ticketID,
						UserID:    userID,
						FileName:  "test.png",
						FileUrl:   "/uploads/test.png",
						MimeType:  "image/png",
						SizeBytes: 1024,
						CreatedAt: time.Now(),
					},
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

			req := httptest.NewRequest("GET", "/api/tickets/"+tc.ticketIDParam+"/attachments", nil)
			req.SetPathValue("id", tc.ticketIDParam)
			rec := httptest.NewRecorder()

			cfg.handlerAttachmentsGet(rec, req, tc.user)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestHandlerAttachmentsCreateValidation(t *testing.T) {
	ticketID := uuid.New()
	userID := uuid.New()
	testUserClient := database.User{ID: userID, Role: "client"}

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	testDB := database.NewMockQuerier(ctrl)
	testDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
		ID:     ticketID,
		UserID: userID,
	}, nil).Times(1)
	testDB.EXPECT().GetGlobalSetting(gomock.Any(), "MAX_UPLOAD_SIZE_BYTES").Return("5242880", nil).Times(1)

	cfg := &apiConfig{DB: testDB}

	req := httptest.NewRequest("POST", "/api/tickets/"+ticketID.String()+"/attachments", bytes.NewReader([]byte("invalid body")))
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()

	cfg.handlerAttachmentsCreate(rec, req, testUserClient)

	if rec.Code == http.StatusOK {
		t.Errorf("Expected failure code for non-multipart body, got %d", rec.Code)
	}
}
