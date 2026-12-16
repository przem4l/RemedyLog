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
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"go.uber.org/mock/gomock"
)

func TestHandlerRoutingRulesCreate(t *testing.T) {
	techID := uuid.New()
	testUserSenior := database.User{ID: uuid.New(), Role: "senior"}

	cases := []struct {
		name          string
		user          database.User
		reqBody       interface{}
		setupMocks    func(db *dbmock.MockQuerier)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name: "Success (Senior)",
			user: testUserSenior,
			reqBody: map[string]interface{}{
				"category":    "Hardware",
				"subcategory": "Printer",
				"assigned_to": techID.String(),
			},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetUserById(gomock.Any(), techID).Return(database.User{ID: techID, Role: "junior"}, nil).Times(1)
				db.EXPECT().CreateRoutingRule(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx interface{}, arg database.CreateRoutingRuleParams) (database.RoutingRule, error) {
					return database.RoutingRule{
						ID:          arg.ID,
						Category:    arg.Category,
						Subcategory: arg.Subcategory,
						AssignedTo:  arg.AssignedTo,
						CreatedAt:   time.Now(),
					}, nil
				}).Times(1)
			},
			expectedCode: http.StatusCreated,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var rule RoutingRule
				if err := json.NewDecoder(rec.Body).Decode(&rule); err != nil {
					t.Fatalf("Failed to decode response: %v", err)
				}
				if rule.Category != "Hardware" {
					t.Errorf("Expected category 'Hardware', got '%s'", rule.Category)
				}
				if rule.AssignedTo != techID {
					t.Errorf("Expected assigned_to %s, got %s", techID, rule.AssignedTo)
				}
			},
		},
		{
			name: "DB Error",
			user: testUserSenior,
			reqBody: map[string]interface{}{
				"category":    "Hardware",
				"assigned_to": techID.String(),
			},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetUserById(gomock.Any(), techID).Return(database.User{ID: techID, Role: "junior"}, nil).Times(1)
				db.EXPECT().CreateRoutingRule(gomock.Any(), gomock.Any()).Return(database.RoutingRule{}, errors.New("db error")).Times(1)
			},
			expectedCode:  http.StatusInternalServerError,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB}

			var bodyBytes []byte
			if str, ok := tc.reqBody.(string); ok {
				bodyBytes = []byte(str)
			} else {
				bodyBytes, _ = json.Marshal(tc.reqBody)
			}

			req := httptest.NewRequest("POST", "/api/routing-rules", bytes.NewReader(bodyBytes))
			rec := httptest.NewRecorder()

			cfg.handlerRoutingRulesCreate(rec, req, tc.user)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
			tc.checkResponse(t, rec)
		})
	}
}

func TestHandlerRoutingRulesGet(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	testDB := dbmock.NewMockQuerier(ctrl)
	testDB.EXPECT().GetAllRoutingRules(gomock.Any()).Return([]database.RoutingRule{
		{ID: uuid.New(), Category: "Hardware"},
	}, nil).Times(1)

	cfg := &apiConfig{DB: testDB}
	req := httptest.NewRequest(http.MethodGet, "/api/routing-rules", nil)
	rec := httptest.NewRecorder()
	cfg.handlerRoutingRulesGet(rec, req, database.User{Role: "junior"})

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var rules []RoutingRule
	if err := json.NewDecoder(rec.Body).Decode(&rules); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(rules) != 1 || rules[0].Category != "Hardware" {
		t.Errorf("unexpected rules: %+v", rules)
	}
}

func TestHandlerRoutingRulesDelete(t *testing.T) {
	testSenior := database.User{ID: uuid.New(), Role: "senior"}
	ruleID := uuid.New()

	t.Run("Delete Success", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		testDB := dbmock.NewMockQuerier(ctrl)
		testDB.EXPECT().DeleteRoutingRule(gomock.Any(), ruleID).Return(int64(1), nil).Times(1)

		cfg := &apiConfig{DB: testDB}
		req := httptest.NewRequest("DELETE", "/api/routing-rules/"+ruleID.String(), nil)
		req.SetPathValue("id", ruleID.String())
		rec := httptest.NewRecorder()

		cfg.handlerRoutingRulesDelete(rec, req, testSenior)
		if rec.Code != http.StatusNoContent {
			t.Errorf("Expected 204 No Content, got %d", rec.Code)
		}
	})

	t.Run("Delete Not Found", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		testDB := dbmock.NewMockQuerier(ctrl)
		testDB.EXPECT().DeleteRoutingRule(gomock.Any(), ruleID).Return(int64(0), nil).Times(1)

		cfg := &apiConfig{DB: testDB}
		req := httptest.NewRequest("DELETE", "/api/routing-rules/"+ruleID.String(), nil)
		req.SetPathValue("id", ruleID.String())
		rec := httptest.NewRecorder()

		cfg.handlerRoutingRulesDelete(rec, req, testSenior)
		if rec.Code != http.StatusNotFound {
			t.Errorf("Expected 404, got %d", rec.Code)
		}
	})
}
