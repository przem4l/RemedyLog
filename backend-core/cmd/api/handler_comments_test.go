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

func TestHandlerCommentsCreate(t *testing.T) {
	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "client"}

	cases := []struct {
		name          string
		reqBody       interface{}
		setupMocks    func(db *database.MockQuerier)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name:    "Success",
			reqBody: map[string]string{"content": "Printer is blinking red again!"},

			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: testUser.ID,
				}, nil).Times(1)
				db.EXPECT().CreateComment(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx interface{}, arg database.CreateCommentParams) (database.TicketComment, error) {
					return database.TicketComment{
						ID:        uuid.New(),
						TicketID:  arg.TicketID,
						UserID:    arg.UserID,
						Content:   arg.Content,
						CreatedAt: time.Now(),
					}, nil
				}).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusCreated,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resComment Comment
				if err := json.NewDecoder(rec.Body).Decode(&resComment); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if resComment.Content != "Printer is blinking red again!" {
					t.Errorf("Expected content, got %s", resComment.Content)
				}
				if resComment.TicketID != ticketID {
					t.Errorf("Expected ticket_id %s, got %s", ticketID, resComment.TicketID)
				}
			},
		},
		{
			name:    "DB Error",
			reqBody: map[string]string{"content": "Printer is blinking red again!"},

			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: testUser.ID,
				}, nil).Times(1)
				db.EXPECT().CreateComment(gomock.Any(), gomock.Any()).Return(database.TicketComment{}, errors.New("db error")).Times(1)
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

			var bodyBytes []byte
			if str, ok := tc.reqBody.(string); ok {
				bodyBytes = []byte(str)
			} else {
				bodyBytes, _ = json.Marshal(tc.reqBody)
			}

			req := httptest.NewRequest("POST", "/api/tickets/"+ticketID.String()+"/comments", bytes.NewReader(bodyBytes))
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerCommentsCreate(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
			tc.checkResponse(t, rec)
		})
	}
}
