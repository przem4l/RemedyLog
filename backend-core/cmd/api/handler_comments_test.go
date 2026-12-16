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

func TestHandlerCommentsCreate(t *testing.T) {
	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "client"}

	cases := []struct {
		name          string
		reqBody       interface{}
		setupMocks    func(db *dbmock.MockQuerier)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name:    "Success",
			reqBody: map[string]string{"content": "Printer is blinking red again!"},

			setupMocks: func(db *dbmock.MockQuerier) {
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

			setupMocks: func(db *dbmock.MockQuerier) {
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

			testDB := dbmock.NewMockQuerier(ctrl)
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

func TestHandlerCommentsCreateBeforeAssign(t *testing.T) {
	ticketID := uuid.New()
	mid := database.User{ID: uuid.New(), Role: "mid"}
	ctrl := gomock.NewController(t)
	db := dbmock.NewMockQuerier(ctrl)
	db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
		ID:     ticketID,
		UserID: uuid.New(),
		Title:  "Inbox",
	}, nil)
	cfg := &apiConfig{DB: db}

	body, _ := json.Marshal(map[string]string{"content": "looking at this"})
	req := httptest.NewRequest("POST", "/api/tickets/"+ticketID.String()+"/comments", bytes.NewReader(body))
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()
	cfg.handlerCommentsCreate(rec, req, mid)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d body %s", rec.Code, rec.Body.String())
	}
}

func TestHandlerCommentsCreateTicketMail(t *testing.T) {
	ticketID := uuid.New()
	owner := database.User{ID: uuid.New(), Role: "client", Email: "client@ghost.local"}
	tech := database.User{ID: uuid.New(), Role: "junior", Email: "junior@ghost.local"}
	ticket := database.Ticket{
		ID:         ticketID,
		UserID:     owner.ID,
		Title:      "Printer jam",
		AssignedTo: uuid.NullUUID{UUID: tech.ID, Valid: true},
	}

	expectCommentCreated := func(db *dbmock.MockQuerier, viewer database.User) {
		db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(ticket, nil).Times(1)
		db.EXPECT().CreateComment(gomock.Any(), gomock.Any()).Return(database.TicketComment{
			ID:       uuid.New(),
			TicketID: ticketID,
			UserID:   viewer.ID,
			Content:  "still broken",
		}, nil).Times(1)
		db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
	}

	t.Run("smtp failure still creates comment", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := dbmock.NewMockQuerier(ctrl)
		expectCommentCreated(db, owner)
		db.EXPECT().GetUserById(gomock.Any(), tech.ID).Return(tech, nil).Times(1)
		mailer := &stubMailer{err: errors.New("smtp down")}
		cfg := &apiConfig{DB: db, Mailer: mailer}

		body, _ := json.Marshal(map[string]string{"content": "still broken"})
		req := httptest.NewRequest("POST", "/api/tickets/"+ticketID.String()+"/comments", bytes.NewReader(body))
		req.SetPathValue("id", ticketID.String())
		rec := httptest.NewRecorder()
		cfg.handlerCommentsCreate(rec, req, owner)

		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201. Body: %s", rec.Code, rec.Body.String())
		}
		if mailer.calls != 1 {
			t.Errorf("mailer calls = %d, want 1", mailer.calls)
		}
		if mailer.to != tech.Email {
			t.Errorf("mail to = %q", mailer.to)
		}
	})

	t.Run("nil mailer still creates comment", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := dbmock.NewMockQuerier(ctrl)
		expectCommentCreated(db, owner)
		cfg := &apiConfig{DB: db}

		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panic: %v", r)
			}
		}()

		body, _ := json.Marshal(map[string]string{"content": "still broken"})
		req := httptest.NewRequest("POST", "/api/tickets/"+ticketID.String()+"/comments", bytes.NewReader(body))
		req.SetPathValue("id", ticketID.String())
		rec := httptest.NewRecorder()
		cfg.handlerCommentsCreate(rec, req, owner)

		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201. Body: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("author does not mail self", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := dbmock.NewMockQuerier(ctrl)
		selfAssigned := ticket
		selfAssigned.AssignedTo = uuid.NullUUID{UUID: owner.ID, Valid: true}
		db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(selfAssigned, nil).Times(1)
		db.EXPECT().CreateComment(gomock.Any(), gomock.Any()).Return(database.TicketComment{
			ID:       uuid.New(),
			TicketID: ticketID,
			UserID:   owner.ID,
			Content:  "still broken",
		}, nil).Times(1)
		db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer}

		body, _ := json.Marshal(map[string]string{"content": "still broken"})
		req := httptest.NewRequest("POST", "/api/tickets/"+ticketID.String()+"/comments", bytes.NewReader(body))
		req.SetPathValue("id", ticketID.String())
		rec := httptest.NewRecorder()
		cfg.handlerCommentsCreate(rec, req, owner)

		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201. Body: %s", rec.Code, rec.Body.String())
		}
		if mailer.calls != 0 {
			t.Errorf("mailer calls = %d, want 0", mailer.calls)
		}
	})
}
