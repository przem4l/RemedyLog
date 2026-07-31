package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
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
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name:         "Missing Client or Tech ID",
			user:         testAdmin,
			reqBody:      map[string]string{"client_id": clientID.String()},
			setupMocks:   func(db *database.MockQuerier) {},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:    "Client Not Found (404)",
			user:    testAdmin,
			reqBody: map[string]string{"client_id": clientID.String(), "technician_id": techID.String()},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserById(gomock.Any(), clientID).Return(database.User{}, errors.New("not found")).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name:    "Technician Not Found (404)",
			user:    testAdmin,
			reqBody: map[string]string{"client_id": clientID.String(), "technician_id": techID.String()},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserById(gomock.Any(), clientID).Return(database.User{ID: clientID}, nil).Times(1)
				db.EXPECT().GetUserById(gomock.Any(), techID).Return(database.User{}, errors.New("not found")).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name:    "Success",
			user:    testAdmin,
			reqBody: map[string]string{"client_id": clientID.String(), "technician_id": techID.String()},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserById(gomock.Any(), clientID).Return(database.User{ID: clientID}, nil).Times(1)
				db.EXPECT().GetUserById(gomock.Any(), techID).Return(database.User{ID: techID}, nil).Times(1)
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

			testDB := database.NewMockQuerier(ctrl)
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

		testDB := database.NewMockQuerier(ctrl)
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
	})

	t.Run("Delete Success", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		testDB := database.NewMockQuerier(ctrl)
		testDB.EXPECT().DeleteVIPRouting(gomock.Any(), ruleID).Return(nil).Times(1)

		cfg := &apiConfig{DB: testDB}
		req := httptest.NewRequest("DELETE", "/api/vip-routing/"+ruleID.String(), nil)
		req.SetPathValue("id", ruleID.String())
		rec := httptest.NewRecorder()

		cfg.handlerVIPRoutingDelete(rec, req, testAdmin)
		if rec.Code != http.StatusNoContent {
			t.Errorf("Expected 244 No Content, got %d", rec.Code)
		}
	})
}
