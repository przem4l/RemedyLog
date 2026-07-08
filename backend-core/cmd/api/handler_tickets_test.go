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
		Priority:    arg.Priority,
		SlaDeadline: arg.SlaDeadline,
	}, nil
}

func (m *mockDB) GetRoleLimit(ctx context.Context, roleName string) (int32, error) {
	if roleName == "junior" {
		return 3, nil
	}
	return 10, nil
}
func (m *mockDB) GetActiveTicketCount(ctx context.Context, assignedTo uuid.NullUUID) (int64, error) {
	return 1, nil
}
func (m *mockDB) AssignTicket(ctx context.Context, arg database.AssignTicketParams) (database.Ticket, error) {
	return database.Ticket{
		ID:         arg.ID,
		AssignedTo: arg.AssignedTo,
		Status:     "Open",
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

func (m *mockDB) GetTicketsForUser(ctx context.Context, userID uuid.UUID) ([]database.Ticket, error) {
	return []database.Ticket{
		{
			ID:          uuid.New(),
			Title:       "Mocked Ticket",
			Description: "Mocked Description",
			UserID:      userID,
		},
	}, nil
}

func TestHandlerTicketsGet(t *testing.T) {
	testDB := &mockDB{}
	cfg := &apiConfig{
		DB: testDB,
	}

	req := httptest.NewRequest("GET", "/api/tickets", nil)
	rec := httptest.NewRecorder()

	testUser := database.User{
		ID: uuid.New(),
	}

	cfg.handlerTicketsGet(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d", rec.Code)
	}

	var resTickets []Ticket
	if err := json.NewDecoder(rec.Body).Decode(&resTickets); err != nil {
		t.Fatalf("Could not decode response: %v", err)
	}

	if len(resTickets) != 1 {
		t.Errorf("Expected 1 ticket in the array, got %d", len(resTickets))
	}
	if resTickets[0].Title != "Mocked Ticket" {
		t.Errorf("Expected title 'Mocked Ticket', got '%s'", resTickets[0].Title)
	}
}

func TestHandlerTicketsAssign(t *testing.T) {
	testDB := &mockDB{}
	cfg := &apiConfig{
		DB: testDB,
	}

	ticketID := uuid.New()

	url := "/api/tickets/" + ticketID.String() + "/assign"
	req := httptest.NewRequest("PUT", url, nil)

	req.SetPathValue("id", ticketID.String())

	rec := httptest.NewRecorder()

	testUser := database.User{
		ID:   uuid.New(),
		Role: "junior",
	}

	cfg.handlerTicketsAssign(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var resTicket Ticket
	if err := json.NewDecoder(rec.Body).Decode(&resTicket); err != nil {
		t.Fatalf("Could not decode response: %v", err)
	}

	if resTicket.AssignedTo == nil || *resTicket.AssignedTo != testUser.ID {
		t.Errorf("Expected ticket to be assigned to %v, got %v", testUser.ID, resTicket.AssignedTo)
	}
}

func (m *mockDB) SuspendTicket(ctx context.Context, arg database.SuspendTicketParams) (database.Ticket, error) {
	return database.Ticket{
		ID:          arg.ID,
		AssignedTo:  arg.AssignedTo,
		IsSuspended: true,
		Status:      "Open",
	}, nil
}

func TestHandlerTicketsSuspend(t *testing.T) {
	testDB := &mockDB{}
	cfg := &apiConfig{
		DB: testDB,
	}

	ticketID := uuid.New()

	url := "/api/tickets/" + ticketID.String() + "/suspend"
	req := httptest.NewRequest("PUT", url, nil)
	req.SetPathValue("id", ticketID.String())

	rec := httptest.NewRecorder()

	testUser := database.User{
		ID:   uuid.New(),
		Role: "junior",
	}

	cfg.handlerTicketsSuspend(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var resTicket Ticket
	if err := json.NewDecoder(rec.Body).Decode(&resTicket); err != nil {
		t.Fatalf("Could not decode response: %v", err)
	}

	if !resTicket.IsSuspended {
		t.Errorf("Expected ticket to be suspended (is_suspended = true), but got false")
	}
}
