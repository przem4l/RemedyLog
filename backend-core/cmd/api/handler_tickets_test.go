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
	"go.uber.org/mock/gomock"
)

func TestHandlerTicketsCreate(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)

	testDB.EXPECT().GetGlobalSetting(gomock.Any(), "AUTO_ROUTING_ENABLED").Return("true", nil).AnyTimes()
	testDB.EXPECT().GetSLAHours(gomock.Any(), gomock.Any()).Return(int32(24), nil).AnyTimes()
	testDB.EXPECT().GetAllRoutingRules(gomock.Any()).Return([]database.RoutingRule{}, nil).AnyTimes()
	testDB.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).AnyTimes()

	testUser := database.User{ID: uuid.New()}

	testDB.EXPECT().CreateTicket(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx interface{}, arg database.CreateTicketParams) (database.Ticket, error) {
		return database.Ticket{
			ID:          uuid.New(),
			Title:       arg.Title,
			Description: arg.Description,
			Category:    arg.Category,
			UserID:      testUser.ID,
		}, nil
	})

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
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	cfg := &apiConfig{DB: testDB}

	testDB.EXPECT().GetTicketsForUser(gomock.Any(), gomock.Any()).Return([]database.Ticket{
		{ID: uuid.New(), Title: "Mocked Ticket"},
	}, nil)

	req := httptest.NewRequest("GET", "/api/tickets", nil)
	rec := httptest.NewRecorder()

	testUser := database.User{ID: uuid.New()}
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
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	cfg := &apiConfig{DB: testDB}

	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "junior"}

	testDB.EXPECT().GetActiveTicketCount(gomock.Any(), gomock.Any()).Return(int64(0), nil)
	testDB.EXPECT().GetRoleLimit(gomock.Any(), "junior").Return(int32(5), nil)

	nullUUID := uuid.NullUUID{UUID: testUser.ID, Valid: true}
	testDB.EXPECT().AssignTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{
		ID:         ticketID,
		AssignedTo: nullUUID,
	}, nil)

	testDB.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).AnyTimes()

	url := "/api/tickets/" + ticketID.String() + "/assign"
	req := httptest.NewRequest("PUT", url, nil)
	req.SetPathValue("id", ticketID.String())

	rec := httptest.NewRecorder()
	cfg.handlerTicketsAssign(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}

func TestHandlerTicketsSuspend(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	cfg := &apiConfig{DB: testDB}

	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "junior"}

	testDB.EXPECT().SuspendTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{
		ID:          ticketID,
		IsSuspended: true,
	}, nil)

	testDB.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).AnyTimes()

	url := "/api/tickets/" + ticketID.String() + "/suspend"
	req := httptest.NewRequest("PUT", url, nil)
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()

	cfg.handlerTicketsSuspend(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}

func TestHandlerUpdateSLA(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	cfg := &apiConfig{DB: testDB}

	testDB.EXPECT().UpdateSLAHours(gomock.Any(), gomock.Any()).Return(database.SlaSetting{
		PriorityLevel: "Critical",
		DeadlineHours: 99,
	}, nil)

	reqBody := parametersUpdateSLA{DeadlineHours: 99}
	bodyBytes, _ := json.Marshal(reqBody)

	req := httptest.NewRequest("PUT", "/api/sla/Critical", bytes.NewReader(bodyBytes))
	req.SetPathValue("priority", "Critical")

	rec := httptest.NewRecorder()
	testUser := database.User{ID: uuid.New(), Role: "senior"}

	cfg.handlerUpdateSLA(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}

func TestHandlerTicketsUnassign(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	cfg := &apiConfig{DB: testDB}

	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "junior"}

	testDB.EXPECT().UnassignTicketOwner(gomock.Any(), gomock.Any()).Return(database.Ticket{ID: ticketID}, nil)
	testDB.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).AnyTimes()

	req := httptest.NewRequest("PUT", "/api/tickets/"+ticketID.String()+"/unassign", nil)
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()

	cfg.handlerTicketsUnassign(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}

func TestHandlerTicketsForceAssign(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	cfg := &apiConfig{DB: testDB}

	ticketID := uuid.New()
	targetID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "senior"}

	nullUUID := uuid.NullUUID{UUID: targetID, Valid: true}

	testDB.EXPECT().GetUserById(gomock.Any(), targetID).Return(database.User{ID: targetID, Role: "junior"}, nil)
	testDB.EXPECT().GetRoleLimit(gomock.Any(), "junior").Return(int32(5), nil)
	testDB.EXPECT().GetActiveTicketCount(gomock.Any(), gomock.Any()).Return(int64(0), nil)

	testDB.EXPECT().ForceAssignTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{
		ID:         ticketID,
		AssignedTo: nullUUID,
	}, nil)

	testDB.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).AnyTimes()

	reqBody := parametersForceAssign{AssignedTo: targetID}
	bodyBytes, _ := json.Marshal(reqBody)

	req := httptest.NewRequest("PUT", "/api/tickets/"+ticketID.String()+"/force_assign", bytes.NewReader(bodyBytes))
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()

	cfg.handlerTicketsForceAssign(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}
