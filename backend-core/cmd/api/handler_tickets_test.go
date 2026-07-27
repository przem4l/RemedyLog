package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/mlclient"
	"go.uber.org/mock/gomock"
)

func TestHandlerTicketsCreate(t *testing.T) {
	testUser := database.User{ID: uuid.New()}

	cases := []struct {
		name          string
		reqBody       interface{}
		setupMocks    func(db *database.MockQuerier, ml *mlclient.MockMLClient)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name: "Success",
			reqBody: parametersCreateTicket{
				Title:       "Test printer",
				Description: "Not working",
				Category:    "Hardware",
			},
			setupMocks: func(db *database.MockQuerier, ml *mlclient.MockMLClient) {
				db.EXPECT().GetVIPRoutingForClient(gomock.Any(), gomock.Any()).Return(database.VipRouting{}, sql.ErrNoRows).AnyTimes()
				db.EXPECT().GetSLAHours(gomock.Any(), gomock.Any()).Return(int32(24), nil).AnyTimes()
				db.EXPECT().GetAllRoutingRules(gomock.Any()).Return([]database.RoutingRule{}, nil).AnyTimes()

				db.EXPECT().CreateTicket(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx interface{}, arg database.CreateTicketParams) (database.Ticket, error) {
					return database.Ticket{
						ID:          uuid.New(),
						Title:       arg.Title,
						Description: arg.Description,
						Category:    arg.Category,
						UserID:      testUser.ID,
					}, nil
				}).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusCreated,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resTicket Ticket
				if err := json.NewDecoder(rec.Body).Decode(&resTicket); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if resTicket.Category != "Hardware" {
					t.Errorf("Expected category Hardware, got %s", resTicket.Category)
				}
			},
		},
		{
			name: "ML Service Error",
			reqBody: parametersCreateTicket{
				Title:       "Test printer",
				Description: "Not working",
				Category:    "Other",
			},
			setupMocks: func(db *database.MockQuerier, ml *mlclient.MockMLClient) {
				db.EXPECT().GetVIPRoutingForClient(gomock.Any(), gomock.Any()).Return(database.VipRouting{}, sql.ErrNoRows).AnyTimes()
				db.EXPECT().GetSLAHours(gomock.Any(), gomock.Any()).Return(int32(24), nil).AnyTimes()
				db.EXPECT().GetAllRoutingRules(gomock.Any()).Return([]database.RoutingRule{}, nil).AnyTimes()

				db.EXPECT().CreateTicket(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx interface{}, arg database.CreateTicketParams) (database.Ticket, error) {
					return database.Ticket{
						ID:          uuid.New(),
						Title:       arg.Title,
						Description: arg.Description,
						Category:    arg.Category,
						UserID:      testUser.ID,
					}, nil
				}).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusCreated,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resTicket Ticket
				if err := json.NewDecoder(rec.Body).Decode(&resTicket); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if resTicket.Category != "Other" {
					t.Errorf("Expected fallback category Other, got %s", resTicket.Category)
				}
			},
		},
		{
			name: "Empty Title",
			reqBody: parametersCreateTicket{
				Description: "Not working",
			},
			setupMocks:    func(db *database.MockQuerier, ml *mlclient.MockMLClient) {},
			expectedCode:  http.StatusBadRequest,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name: "Invalid Priority",
			reqBody: parametersCreateTicket{
				Title:       "Test printer",
				Description: "Not working",
				Priority:    "SuperHigh",
				Category:    "Hardware",
			},
			setupMocks: func(db *database.MockQuerier, ml *mlclient.MockMLClient) {
				db.EXPECT().GetVIPRoutingForClient(gomock.Any(), gomock.Any()).Return(database.VipRouting{}, sql.ErrNoRows).AnyTimes()
			},
			expectedCode:  http.StatusBadRequest,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name: "DB Error",
			reqBody: parametersCreateTicket{
				Title:       "Test printer",
				Description: "Not working",
				Category:    "Hardware",
			},
			setupMocks: func(db *database.MockQuerier, ml *mlclient.MockMLClient) {
				db.EXPECT().GetVIPRoutingForClient(gomock.Any(), gomock.Any()).Return(database.VipRouting{}, sql.ErrNoRows).AnyTimes()
				db.EXPECT().GetSLAHours(gomock.Any(), gomock.Any()).Return(int32(24), nil).AnyTimes()
				db.EXPECT().GetAllRoutingRules(gomock.Any()).Return([]database.RoutingRule{}, nil).AnyTimes()

				db.EXPECT().CreateTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, errors.New("db error")).Times(1)
			},
			expectedCode:  http.StatusInternalServerError,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name: "Auto-Routing Match",
			reqBody: parametersCreateTicket{
				Title:       "Issue with network",
				Description: "No internet",
				Category:    "Hardware",
			},
			setupMocks: func(db *database.MockQuerier, ml *mlclient.MockMLClient) {
				db.EXPECT().GetVIPRoutingForClient(gomock.Any(), gomock.Any()).Return(database.VipRouting{}, sql.ErrNoRows).AnyTimes()
				db.EXPECT().GetSLAHours(gomock.Any(), gomock.Any()).Return(int32(24), nil).AnyTimes()

				targetUUID := uuid.New()
				db.EXPECT().GetAllRoutingRules(gomock.Any()).Return([]database.RoutingRule{
					{
						Category: "Hardware",
						Subcategory: sql.NullString{
							Valid: false,
						},
						AssignedTo: targetUUID,
					},
				}, nil).Times(1)

				db.EXPECT().GetUserById(gomock.Any(), targetUUID).Return(database.User{ID: targetUUID, Role: "senior"}, nil).AnyTimes()
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), gomock.Any()).Return(database.RoleSetting{
					MaxConcurrentTickets: 10,
				}, nil).AnyTimes()
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).AnyTimes()

				db.EXPECT().CreateTicket(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx interface{}, arg database.CreateTicketParams) (database.Ticket, error) {
					if !arg.AssignedTo.Valid {
						t.Errorf("Expected ticket to be assigned, but AssignedTo is invalid")
					} else if arg.AssignedTo.UUID != targetUUID {
						t.Errorf("Expected ticket to be assigned to %v, got %v", targetUUID, arg.AssignedTo.UUID)
					}
					return database.Ticket{
						ID:          uuid.New(),
						Title:       arg.Title,
						Description: arg.Description,
						Category:    arg.Category,
						UserID:      testUser.ID,
						AssignedTo:  arg.AssignedTo,
					}, nil
				}).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(2)
			},
			expectedCode: http.StatusCreated,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resTicket Ticket
				if err := json.NewDecoder(rec.Body).Decode(&resTicket); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if resTicket.AssignedTo == nil {
					t.Errorf("Expected ticket to be auto-routed and assigned in response")
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			mockML := mlclient.NewMockMLClient(ctrl)

			tc.setupMocks(testDB, mockML)

			cfg := &apiConfig{
				DB:       testDB,
				MLClient: mockML,
				Logger:   slog.New(slog.NewJSONHandler(io.Discard, nil)),
			}

			var bodyBytes []byte
			if str, ok := tc.reqBody.(string); ok {
				bodyBytes = []byte(str)
			} else {
				bodyBytes, _ = json.Marshal(tc.reqBody)
			}

			req := httptest.NewRequest("POST", "/api/tickets", bytes.NewReader(bodyBytes))
			rec := httptest.NewRecorder()

			cfg.handlerTicketsCreate(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}

			tc.checkResponse(t, rec)
		})
	}
}

func TestHandlerTicketsGet(t *testing.T) {
	testUser := database.User{ID: uuid.New()}

	cases := []struct {
		name          string
		setupMocks    func(db *database.MockQuerier)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name: "Success",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketsForUser(gomock.Any(), gomock.Any()).Return([]database.Ticket{
					{ID: uuid.New(), Title: "Mocked Ticket"},
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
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
			},
		},
		{
			name: "DB Error",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketsForUser(gomock.Any(), gomock.Any()).Return(nil, errors.New("db error")).AnyTimes()
			},
			expectedCode:  http.StatusInternalServerError,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)

			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			req := httptest.NewRequest("GET", "/api/tickets", nil)
			rec := httptest.NewRecorder()

			cfg.handlerTicketsGet(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
			tc.checkResponse(t, rec)
		})
	}
}

func TestHandlerTicketsSuspend(t *testing.T) {
	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "junior"}

	cases := []struct {
		name         string
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Success",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().SuspendTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{
					ID:          ticketID,
					IsSuspended: true,
				}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name: "DB Error",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().SuspendTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			url := "/api/tickets/" + ticketID.String() + "/suspend"
			req := httptest.NewRequest("PUT", url, nil)
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerTicketsSuspend(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}

func TestHandlerTicketsResume(t *testing.T) {
	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "junior"}

	cases := []struct {
		name         string
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Success",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().ResumeTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{
					ID:          ticketID,
					IsSuspended: false,
				}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name: "DB Error",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().ResumeTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			url := "/api/tickets/" + ticketID.String() + "/resume"
			req := httptest.NewRequest("PUT", url, nil)
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerTicketsResume(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}

func TestHandlerUpdateSLA(t *testing.T) {
	testUser := database.User{ID: uuid.New(), Role: "senior"}

	cases := []struct {
		name         string
		reqBody      interface{}
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name:    "Success",
			reqBody: parametersUpdateSLA{DeadlineHours: 99},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().UpdateSLAHours(gomock.Any(), gomock.Any()).Return(database.SlaSetting{
					PriorityLevel: "Critical",
					DeadlineHours: 99,
				}, nil).Times(1)
				db.EXPECT().UpdateUnassignedTicketSLAs(gomock.Any(), gomock.Any()).Return(nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			var bodyBytes []byte
			if str, ok := tc.reqBody.(string); ok {
				bodyBytes = []byte(str)
			} else {
				bodyBytes, _ = json.Marshal(tc.reqBody)
			}

			req := httptest.NewRequest("PUT", "/api/sla/Critical", bytes.NewReader(bodyBytes))
			req.SetPathValue("priority", "Critical")
			rec := httptest.NewRecorder()

			cfg.handlerUpdateSLA(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}

func TestHandlerTicketsUnassign(t *testing.T) {
	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "junior"}

	cases := []struct {
		name         string
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Success",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().UnassignTicketOwner(gomock.Any(), gomock.Any()).Return(database.Ticket{ID: ticketID}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name: "DB Error",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().UnassignTicketOwner(gomock.Any(), gomock.Any()).Return(database.Ticket{}, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			req := httptest.NewRequest("PUT", "/api/tickets/"+ticketID.String()+"/unassign", nil)
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerTicketsUnassign(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}

func TestHandlerTicketsForceAssign(t *testing.T) {
	ticketID := uuid.New()
	targetID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "senior"}

	cases := []struct {
		name         string
		reqBody      interface{}
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name:    "Success",
			reqBody: parametersForceAssign{AssignedTo: targetID},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserById(gomock.Any(), targetID).Return(database.User{ID: targetID, Role: "junior"}, nil).AnyTimes()
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 5}, nil).AnyTimes()
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).AnyTimes()

				nullUUID := uuid.NullUUID{UUID: targetID, Valid: true}
				db.EXPECT().ForceAssignTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{
					ID:         ticketID,
					AssignedTo: nullUUID,
				}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name:    "Target Limit Exceeded",
			reqBody: parametersForceAssign{AssignedTo: targetID},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserById(gomock.Any(), targetID).Return(database.User{ID: targetID, Role: "junior"}, nil).AnyTimes()
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 5}, nil).AnyTimes()
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(5), nil).AnyTimes()
			},
			expectedCode: http.StatusForbidden,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			var bodyBytes []byte
			if str, ok := tc.reqBody.(string); ok {
				bodyBytes = []byte(str)
			} else {
				bodyBytes, _ = json.Marshal(tc.reqBody)
			}

			req := httptest.NewRequest("PUT", "/api/tickets/"+ticketID.String()+"/force_assign", bytes.NewReader(bodyBytes))
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerTicketsForceAssign(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}
