package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func TestHandlerAuditLogsGet(t *testing.T) {
	testDB := &mockDB{}
	cfg := &apiConfig{DB: testDB}

	ticketID := uuid.New()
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
