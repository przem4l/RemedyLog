package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"go.uber.org/mock/gomock"
)

func TestHandlerUsersCreate(t *testing.T) {
	cases := []struct {
		name          string
		reqBody       interface{}
		setupMocks    func(db *dbmock.MockQuerier)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name: "Success",
			reqBody: map[string]string{
				"email":    "test@example.com",
				"password": "StrongPassword1!",
				"role":     "client",
			},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().CreateUser(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx interface{}, arg database.CreateUserParams) (database.User, error) {
					return database.User{
						ID:    uuid.New(),
						Email: arg.Email,
					}, nil
				}).Times(1)
			},
			expectedCode: http.StatusCreated,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resUser User
				if err := json.NewDecoder(rec.Body).Decode(&resUser); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if resUser.Email != "test@example.com" {
					t.Errorf("Expected email test@example.com, got %s", resUser.Email)
				}
			},
		},
		{
			name: "DB Error",
			reqBody: map[string]string{
				"email":    "test@example.com",
				"password": "StrongPassword1!",
				"role":     "client",
			},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().CreateUser(gomock.Any(), gomock.Any()).Return(database.User{}, errors.New("db error")).Times(1)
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

			req := httptest.NewRequest("POST", "/api/users", bytes.NewReader(bodyBytes))
			rec := httptest.NewRecorder()

			cfg.handlerUsersCreate(rec, req, database.User{Role: "admin"})

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
			tc.checkResponse(t, rec)
		})
	}
}

func TestHandlerUsersGet(t *testing.T) {
	testUser := database.User{
		ID:    uuid.New(),
		Email: "test@example.com",
	}

	cases := []struct {
		name          string
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name:         "Success",
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resUser User
				if err := json.NewDecoder(rec.Body).Decode(&resUser); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if resUser.Email != "test@example.com" {
					t.Errorf("Expected email test@example.com, got %s", resUser.Email)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &apiConfig{}

			req := httptest.NewRequest("GET", "/api/users", nil)
			rec := httptest.NewRecorder()

			cfg.handlerUsersGet(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
			tc.checkResponse(t, rec)
		})
	}
}

func TestHandlerUsersList(t *testing.T) {
	junior := database.User{ID: uuid.New(), Role: "junior"}

	cases := []struct {
		name         string
		setupMocks   func(db *dbmock.MockQuerier)
		expectedCode int
		check        func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name: "DB Error",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().ListUsers(gomock.Any()).Return(nil, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name: "Success omits password and uses snake_case",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().ListUsers(gomock.Any()).Return([]database.User{
					{
						ID:             uuid.New(),
						Email:          "ada@example.com",
						Role:           "client",
						HashedPassword: "should-not-leak",
					},
					{
						ID:             uuid.New(),
						Email:          "bob@example.com",
						Role:           "junior",
						HashedPassword: "should-not-leak",
					},
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			check: func(t *testing.T, rec *httptest.ResponseRecorder) {
				body := rec.Body.Bytes()
				if bytes.Contains(body, []byte("hashed_password")) || bytes.Contains(body, []byte("should-not-leak")) {
					t.Fatalf("password leaked in list payload: %s", body)
				}
				var users []User
				if err := json.Unmarshal(body, &users); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if len(users) != 2 || users[0].Email != "ada@example.com" || users[0].Role != "client" {
					t.Fatalf("unexpected users: %+v", users)
				}
			},
		},
		{
			name: "Empty list is JSON array",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().ListUsers(gomock.Any()).Return(nil, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			check: func(t *testing.T, rec *httptest.ResponseRecorder) {
				if rec.Body.String() != "[]\n" && rec.Body.String() != "[]" {
					t.Errorf("expected [], got %q", rec.Body.String())
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB}

			req := httptest.NewRequest(http.MethodGet, "/api/users/list", nil)
			rec := httptest.NewRecorder()
			cfg.handlerUsersList(rec, req, junior)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
			if tc.check != nil {
				tc.check(t, rec)
			}
		})
	}
}

func TestHandlerUsersUpdateRole(t *testing.T) {
	adminID := uuid.New()
	targetID := uuid.New()
	admin := database.User{ID: adminID, Role: "admin"}

	cases := []struct {
		name         string
		actor        database.User
		idParam      string
		body         interface{}
		setupMocks   func(db *dbmock.MockQuerier)
		expectedCode int
		check        func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name:         "Invalid user ID",
			actor:        admin,
			idParam:      "not-a-uuid",
			body:         map[string]string{"role": "junior"},
			setupMocks:   func(db *dbmock.MockQuerier) {},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:         "Cannot change own role",
			actor:        admin,
			idParam:      adminID.String(),
			body:         map[string]string{"role": "junior"},
			setupMocks:   func(db *dbmock.MockQuerier) {},
			expectedCode: http.StatusForbidden,
		},
		{
			name:         "Invalid role",
			actor:        admin,
			idParam:      targetID.String(),
			body:         map[string]string{"role": "owner"},
			setupMocks:   func(db *dbmock.MockQuerier) {},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:    "User not found",
			actor:   admin,
			idParam: targetID.String(),
			body:    map[string]string{"role": "junior"},
			setupMocks: func(db *dbmock.MockQuerier) {
				// The role change locks the user row first; a missing row
				// ends there.
				db.EXPECT().LockUserForUpdate(gomock.Any(), targetID).Return(database.User{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name:    "Success",
			actor:   admin,
			idParam: targetID.String(),
			body:    map[string]string{"role": "junior"},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().LockUserForUpdate(gomock.Any(), targetID).Return(database.User{ID: targetID, Role: "client"}, nil).Times(1)
				db.EXPECT().UpdateUserRole(gomock.Any(), database.UpdateUserRoleParams{
					Role: "junior",
					ID:   targetID,
				}).Return(database.User{
					ID:    targetID,
					Email: "client@ghost.local",
					Role:  "junior",
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			check: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var res User
				if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if res.ID != targetID || res.Role != "junior" || res.Email != "client@ghost.local" {
					t.Fatalf("unexpected user: %+v", res)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB, runTx: passthroughTx(testDB)}

			bodyBytes, _ := json.Marshal(tc.body)
			req := httptest.NewRequest(http.MethodPut, "/api/users/"+tc.idParam+"/role", bytes.NewReader(bodyBytes))
			req.SetPathValue("id", tc.idParam)
			rec := httptest.NewRecorder()
			cfg.handlerUsersUpdateRole(rec, req, tc.actor)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
			if tc.check != nil {
				tc.check(t, rec)
			}
		})
	}
}
