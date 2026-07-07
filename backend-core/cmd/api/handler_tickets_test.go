package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/mlclient"
)

type mockDB struct {
	database.Querier
}

func (m *mockDB) CreateTicket(ctx context.Context, arg database.CreateTicketParams) (database.Ticket, error) {
	return database.Ticket{
		ID:          uuid.New(),
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
		Title:       arg.Title,
		Description: arg.Description,
		Status:      "Open",
		UserID:      arg.UserID,
		Category:    arg.Category,
		Subcategory: arg.Subcategory,
	}, nil
}

func TestHandlerTicketsCreate(t *testing.T) {
	testDB := &mockDB{}
	
	mockML := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		subcat := "Printer"
		res := mlclient.CategorizeResponse{
			Category:    "Hardware",
			Subcategory: &subcat,
		}
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(res)
	}))
	defer mockML.Close()
	
	cfg := &apiConfig{
		DB:       testDB,
		MLClient: mlclient.NewClient(mockML.URL),
	}
	
	reqBody := parametersCreateTicket{
		Title:       "Test printer",
		Description: "Not working",
	}
	bodyBytes, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/api/tickets", bytes.NewReader(bodyBytes))
	
	rec := httptest.NewRecorder()
	
	testUser := database.User{
		ID: uuid.New(),
	}
	
	cfg.handlerTicketsCreate(rec, req, testUser)
	
	if rec.Code != http.StatusCreated {
		t.Errorf("Expected status 201 Created, got %d", rec.Code)
	}
	var resTicket Ticket
	if err := json.NewDecoder(rec.Body).Decode(&resTicket); err != nil {
		t.Fatalf("Could not decode response: %v", err)
	}
	if resTicket.Category != "Hardware" {
		t.Errorf("Expected category Hardware, got %s", resTicket.Category)
	}
}