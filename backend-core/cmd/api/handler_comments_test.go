package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func TestHandlerCommentsCreate(t *testing.T) {
	testDB := &mockDB{}
	cfg := &apiConfig{DB: testDB}

	ticketID := uuid.New()
	reqBody := parametersCreateComment{Content: "Printer is blinking red again!"}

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
