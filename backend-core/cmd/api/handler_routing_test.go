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

func TestHandlerRoutingRulesCreate_Forbidden(t *testing.T) {
	testDB := &mockDB{}
	cfg := &apiConfig{DB: testDB}

	body := []byte(`{"keyword": "printer", "assigned_to": "` + uuid.New().String() + `"}`)
	req := httptest.NewRequest("POST", "/api/routing-rules", bytes.NewBuffer(body))
	rec := httptest.NewRecorder()

	testUser := database.User{ID: uuid.New(), Role: "junior"}
	cfg.handlerRoutingRulesCreate(rec, req, testUser)

	if rec.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 Forbidden, got %d", rec.Code)
	}
}

func TestHandlerRoutingRulesCreate_Success(t *testing.T) {
	testDB := &mockDB{}
	cfg := &apiConfig{DB: testDB}

	techID := uuid.New()
	body := []byte(`{"keyword": "network", "assigned_to": "` + techID.String() + `"}`)
	req := httptest.NewRequest("POST", "/api/routing-rules", bytes.NewBuffer(body))
	rec := httptest.NewRecorder()

	testUser := database.User{ID: uuid.New(), Role: "senior"}
	cfg.handlerRoutingRulesCreate(rec, req, testUser)

	if rec.Code != http.StatusCreated {
		t.Errorf("Expected status 201 Created, got %d", rec.Code)
	}

	var rule database.RoutingRule
	if err := json.NewDecoder(rec.Body).Decode(&rule); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if rule.Keyword != "network" {
		t.Errorf("Expected keyword 'network', got '%s'", rule.Keyword)
	}
}
