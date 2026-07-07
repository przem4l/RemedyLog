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
)

func (m *mockDB) CreateUser(ctx context.Context, arg database.CreateUserParams) (database.User, error) {
	return database.User{
		ID:             uuid.New(),
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
		Email:          arg.Email,
		HashedPassword: arg.HashedPassword,
		ApiKey:         "test-api-key",
		Role:           "client",
	}, nil
}

func TestHandlerUsersCreate(t *testing.T) {
	testDB := &mockDB{}

	cfg := &apiConfig{
		DB: testDB,
	}

	reqBody := map[string]string{
		"email":    "test@example.com",
		"password": "password",
	}
	bodyBytes, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/api/users", bytes.NewReader(bodyBytes))
	rec := httptest.NewRecorder()

	cfg.handlerUsersCreate(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("Expected status 201 Created, got %d", rec.Code)
	}

	var resUser User
	if err := json.NewDecoder(rec.Body).Decode(&resUser); err != nil {
		t.Fatalf("Could not decode response: %v", err)
	}

	if resUser.Email != "test@example.com" {
		t.Errorf("Expected email test@example.com, got %s", resUser.Email)
	}
}

func TestHandlerUsersGet(t *testing.T) {
	cfg := &apiConfig{}

	req := httptest.NewRequest("GET", "/api/users", nil)
	rec := httptest.NewRecorder()

	testUser := database.User{
		ID:    uuid.New(),
		Email: "test@example.com",
	}

	cfg.handlerUsersGet(rec, req, testUser)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d", rec.Code)
	}

	var resUser User
	json.NewDecoder(rec.Body).Decode(&resUser)

	if resUser.Email != "test@example.com" {
		t.Errorf("Expected email test@example.com, got %s", resUser.Email)
	}
}
