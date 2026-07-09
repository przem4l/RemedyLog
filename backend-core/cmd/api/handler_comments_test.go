package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"go.uber.org/mock/gomock"
)

func TestHandlerCommentsCreate(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	cfg := &apiConfig{DB: testDB}

	ticketID := uuid.New()
	reqBody := parametersCreateComment{Content: "Printer is blinking red again!"}

	testDB.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).AnyTimes()
	testDB.EXPECT().CreateComment(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx interface{}, arg database.CreateCommentParams) (database.TicketComment, error) {
		return database.TicketComment{
			ID:        uuid.New(),
			TicketID:  arg.TicketID,
			UserID:    arg.UserID,
			Content:   arg.Content,
			CreatedAt: time.Now(),
		}, nil
	})

	bodyBytes, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/api/tickets/"+ticketID.String()+"/comments", bytes.NewBuffer(bodyBytes))
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()

	testUser := database.User{ID: uuid.New(), Role: "client"}
	cfg.handlerCommentsCreate(rec, req, testUser)

	if rec.Code != http.StatusCreated {
		t.Errorf("Expected status 201 Created, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}
