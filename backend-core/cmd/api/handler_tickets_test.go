package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/mlclient"
)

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

func TestHandlerUpdateSLA(t *testing.T) {
	testDB := &mockDB{}
	cfg := &apiConfig{
		DB: testDB,
	}

	reqBody := parametersUpdateSLA{
		DeadlineHours: 99,
	}
	bodyBytes, _ := json.Marshal(reqBody)

	req := httptest.NewRequest("PUT", "/api/sla/Critical", bytes.NewReader(bodyBytes))
	req.SetPathValue("priority", "Critical")

	rec := httptest.NewRecorder()

	testUser := database.User{
		ID:   uuid.New(),
		Role: "senior",
	}

	cfg.handlerUpdateSLA(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var resSetting database.SlaSetting
	if err := json.NewDecoder(rec.Body).Decode(&resSetting); err != nil {
		t.Fatalf("Could not decode response: %v", err)
	}

	if resSetting.DeadlineHours != 99 {
		t.Errorf("Expected deadline hours to be 99, got %d", resSetting.DeadlineHours)
	}
}

func TestHandlerTicketsUnassign(t *testing.T) {
	testDB := &mockDB{}
	cfg := &apiConfig{DB: testDB}

	ticketID := uuid.New()
	req := httptest.NewRequest("PUT", "/api/tickets/"+ticketID.String()+"/unassign", nil)
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()

	testUser := database.User{ID: uuid.New(), Role: "junior"}
	cfg.handlerTicketsUnassign(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}

func TestHandlerTicketsForceAssign(t *testing.T) {
	testDB := &mockDB{}
	cfg := &apiConfig{DB: testDB}

	ticketID := uuid.New()
	targetID := uuid.New()

	reqBody := parametersForceAssign{AssignedTo: targetID}
	bodyBytes, _ := json.Marshal(reqBody)

	req := httptest.NewRequest("PUT", "/api/tickets/"+ticketID.String()+"/force_assign", bytes.NewReader(bodyBytes))
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()

	testUser := database.User{ID: uuid.New(), Role: "senior"}
	cfg.handlerTicketsForceAssign(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}
