package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"go.uber.org/mock/gomock"
)

func TestHandlerVIPRoutingCreate(t *testing.T) {
	testAdmin := database.User{ID: uuid.New(), Role: "admin"}
	clientID := uuid.New()
	techID := uuid.New()

	cases := []struct {
		name         string
		user         database.User
		reqBody      interface{}
		setupMocks   func(db *dbmock.MockQuerier)
		expectedCode int
	}{
		{
			name:         "Missing Client or Tech ID",
			user:         testAdmin,
			reqBody:      map[string]string{"client_id": clientID.String()},
			setupMocks:   func(db *dbmock.MockQuerier) {},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:    "Client Not Found (404)",
			user:    testAdmin,
			reqBody: map[string]string{"client_id": clientID.String(), "technician_id": techID.String()},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetUserById(gomock.Any(), clientID).Return(database.User{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name:    "Client Lookup DB Error (500)",
			user:    testAdmin,
			reqBody: map[string]string{"client_id": clientID.String(), "technician_id": techID.String()},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetUserById(gomock.Any(), clientID).Return(database.User{}, errors.New("db down")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name:    "Technician Not Found (404)",
			user:    testAdmin,
			reqBody: map[string]string{"client_id": clientID.String(), "technician_id": techID.String()},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetUserById(gomock.Any(), clientID).Return(database.User{ID: clientID}, nil).Times(1)
				db.EXPECT().GetUserById(gomock.Any(), techID).Return(database.User{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name:    "Duplicate Client (409)",
			user:    testAdmin,
			reqBody: map[string]string{"client_id": clientID.String(), "technician_id": techID.String()},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetUserById(gomock.Any(), clientID).Return(database.User{ID: clientID}, nil).Times(1)
				db.EXPECT().GetUserById(gomock.Any(), techID).Return(database.User{ID: techID, Role: "mid"}, nil).Times(1)
				db.EXPECT().CreateVIPRouting(gomock.Any(), database.CreateVIPRoutingParams{
					ClientID:     clientID,
					TechnicianID: techID,
				}).Return(database.VipRouting{}, &pq.Error{Code: "23505"}).Times(1)
			},
			expectedCode: http.StatusConflict,
		},
		{
			name:    "Success",
			user:    testAdmin,
			reqBody: map[string]string{"client_id": clientID.String(), "technician_id": techID.String()},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetUserById(gomock.Any(), clientID).Return(database.User{ID: clientID}, nil).Times(1)
				db.EXPECT().GetUserById(gomock.Any(), techID).Return(database.User{ID: techID, Role: "mid"}, nil).Times(1)
				db.EXPECT().CreateVIPRouting(gomock.Any(), database.CreateVIPRoutingParams{
					ClientID:     clientID,
					TechnicianID: techID,
				}).Return(database.VipRouting{
					ID:           uuid.New(),
					ClientID:     clientID,
					TechnicianID: techID,
					CreatedAt:    time.Now(),
				}, nil).Times(1)
			},
			expectedCode: http.StatusCreated,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB}

			bodyBytes, _ := json.Marshal(tc.reqBody)
			req := httptest.NewRequest("POST", "/api/vip-routing", bytes.NewReader(bodyBytes))
			rec := httptest.NewRecorder()

			cfg.handlerVIPRoutingCreate(rec, req, tc.user)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestHandlerVIPRoutingGetAllAndDelete(t *testing.T) {
	testAdmin := database.User{ID: uuid.New(), Role: "admin"}
	ruleID := uuid.New()

	t.Run("GetAll Success", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		testDB := dbmock.NewMockQuerier(ctrl)
		testDB.EXPECT().GetAllVIPRoutings(gomock.Any()).Return([]database.VipRouting{
			{ID: ruleID, ClientID: uuid.New(), TechnicianID: uuid.New(), CreatedAt: time.Now()},
		}, nil).Times(1)

		cfg := &apiConfig{DB: testDB}
		req := httptest.NewRequest("GET", "/api/vip-routing", nil)
		rec := httptest.NewRecorder()

		cfg.handlerVIPRoutingGetAll(rec, req, testAdmin)
		if rec.Code != http.StatusOK {
			t.Errorf("Expected 200 OK, got %d", rec.Code)
		}
		var routings []VIPRouting
		if err := json.NewDecoder(rec.Body).Decode(&routings); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(routings) != 1 || routings[0].ID != ruleID {
			t.Errorf("expected snake_case VIP DTO, got %+v", routings)
		}
	})

	t.Run("Delete Success", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		testDB := dbmock.NewMockQuerier(ctrl)
		testDB.EXPECT().DeleteVIPRouting(gomock.Any(), ruleID).Return(int64(1), nil).Times(1)

		cfg := &apiConfig{DB: testDB}
		req := httptest.NewRequest("DELETE", "/api/vip-routing/"+ruleID.String(), nil)
		req.SetPathValue("id", ruleID.String())
		rec := httptest.NewRecorder()

		cfg.handlerVIPRoutingDelete(rec, req, testAdmin)
		if rec.Code != http.StatusNoContent {
			t.Errorf("Expected 204 No Content, got %d", rec.Code)
		}
	})

	t.Run("Delete Not Found", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		testDB := dbmock.NewMockQuerier(ctrl)
		testDB.EXPECT().DeleteVIPRouting(gomock.Any(), ruleID).Return(int64(0), nil).Times(1)

		cfg := &apiConfig{DB: testDB}
		req := httptest.NewRequest("DELETE", "/api/vip-routing/"+ruleID.String(), nil)
		req.SetPathValue("id", ruleID.String())
		rec := httptest.NewRecorder()

		cfg.handlerVIPRoutingDelete(rec, req, testAdmin)
		if rec.Code != http.StatusNotFound {
			t.Errorf("Expected 404, got %d", rec.Code)
		}
	})
}
