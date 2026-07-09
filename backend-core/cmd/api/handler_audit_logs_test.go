package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"go.uber.org/mock/gomock"
)

func TestHandlerAuditLogsGet(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	cfg := &apiConfig{DB: testDB}

	ticketID := uuid.New()

	testDB.EXPECT().GetAuditLogsForTicket(gomock.Any(), ticketID).Return([]database.AuditLog{
		{
			ID:        uuid.New(),
			TicketID:  ticketID,
			Action:    "STATUS_CHANGE",
			UserID:    uuid.New(),
			CreatedAt: time.Now(),
		},
	}, nil)

	req := httptest.NewRequest("GET", "/api/tickets/"+ticketID.String()+"/logs", nil)
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()

	testUser := database.User{ID: uuid.New(), Role: "client"}
	cfg.handlerAuditLogsGet(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var resLogs []database.AuditLog
	if err := json.NewDecoder(rec.Body).Decode(&resLogs); err != nil {
		t.Fatalf("Could not decode response: %v", err)
	}

	if len(resLogs) != 1 {
		t.Errorf("Expected 1 audit log, got %d", len(resLogs))
	}
}
