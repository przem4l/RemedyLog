package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/mlclient"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
	"go.uber.org/mock/gomock"
)

func TestE2EFlow(t *testing.T) {
	ctx := context.Background()

	postgresContainer, err := postgres.Run(ctx,
		"postgres:15-alpine",
		postgres.WithDatabase("testdb"),
		postgres.WithUsername("user"),
		postgres.WithPassword("password"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(60*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("Failed to start container: %v", err)
	}
	defer func() {
		if err := postgresContainer.Terminate(ctx); err != nil {
			t.Fatalf("Failed to terminate container: %v", err)
		}
	}()

	connStr, err := postgresContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("Failed to get connection string: %v", err)
	}

	db, err := sql.Open("postgres", connStr)
	if err != nil {
		t.Fatalf("Failed to connect to db: %v", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		t.Fatalf("Failed to ping db: %v", err)
	}

	err = filepath.WalkDir("../../sql/schema", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".sql") {
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			parts := strings.Split(string(content), "-- +goose Down")
			if len(parts) > 0 {
				_, err = db.Exec(parts[0])
				if err != nil {
					return fmt.Errorf("error executing %s: %v", path, err)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Failed to run migrations: %v", err)
	}

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockML := mlclient.NewMockMLClient(ctrl)
	subcat := "Word" // must be in ticketCatalog["Software"]: create rejects unknown subcategories
	subConf := 0.55
	mockML.EXPECT().CategorizeTicket(gomock.Any(), gomock.Any(), gomock.Any()).Return(mlclient.CategorizeResponse{
		Category:              "Software",
		Subcategory:           &subcat,
		CategoryConfidence:    0.91,
		SubcategoryConfidence: &subConf,
	}, nil).AnyTimes()

	cfg := &apiConfig{
		DB:        database.New(db),
		runTx:     sqlTxRunner(db),
		MLClient:  mockML,
		Logger:    slog.New(slog.NewJSONHandler(os.Stdout, nil)),
		JWTSecret: "test-secret",
	}

	router := cfg.SetupRouter()
	srv := httptest.NewServer(router)
	defer srv.Close()

	client := &http.Client{Timeout: 5 * time.Second}

	adminID := uuid.New()
	adminToken, _ := auth.MakeJWT(adminID, cfg.JWTSecret, time.Hour)
	_, err = db.Exec(`INSERT INTO users (id, created_at, updated_at, email, hashed_password, role, requires_password_change) 
		VALUES ($1, NOW(), NOW(), 'admin@test.com', 'xyz', 'admin', false)`, adminID)
	if err != nil {
		t.Fatalf("Failed to insert admin: %v", err)
	}

	userReqBody := map[string]string{
		"email":    "e2e@test.com",
		"password": "Secretpassword123!",
		"role":     "junior",
	}
	userJSON, _ := json.Marshal(userReqBody)
	req1, _ := http.NewRequest("POST", srv.URL+"/api/users", bytes.NewBuffer(userJSON))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("Authorization", "Bearer "+adminToken)

	res1, err := client.Do(req1)
	if err != nil {
		t.Fatalf("Error making POST /api/users request: %v", err)
	}
	defer res1.Body.Close()

	if res1.StatusCode != http.StatusCreated {
		t.Fatalf("Expected status 201 for User creation, got %d", res1.StatusCode)
	}

	var userRes struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	}
	if err := json.NewDecoder(res1.Body).Decode(&userRes); err != nil {
		t.Fatalf("Failed to decode user response: %v", err)
	}

	loginBody := map[string]string{
		"email":        "e2e@test.com",
		"old_password": "Secretpassword123!",
		"new_password": "Newsecretpassword123!",
	}
	loginJSON, _ := json.Marshal(loginBody)
	reqLogin, _ := http.NewRequest("POST", srv.URL+"/api/users/change-password", bytes.NewBuffer(loginJSON))
	reqLogin.Header.Set("Content-Type", "application/json")
	resLogin, err := client.Do(reqLogin)
	if err != nil {
		t.Fatalf("Error making POST /api/users/change-password request: %v", err)
	}
	defer resLogin.Body.Close()

	var loginRes struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resLogin.Body).Decode(&loginRes); err != nil {
		t.Fatalf("Failed to decode login response: %v", err)
	}

	if loginRes.Token == "" {
		t.Fatalf("Expected valid Token from change-password, got empty string")
	}

	suggestBody := map[string]string{
		"title":       "E2E Integration Failure",
		"description": "The system is down completely.",
	}
	suggestJSON, _ := json.Marshal(suggestBody)
	reqSuggest, _ := http.NewRequest("POST", srv.URL+"/api/tickets/suggest-category", bytes.NewBuffer(suggestJSON))
	reqSuggest.Header.Set("Content-Type", "application/json")
	reqSuggest.Header.Set("Authorization", "Bearer "+loginRes.Token)

	resSuggest, err := client.Do(reqSuggest)
	if err != nil {
		t.Fatalf("Error making POST /suggest-category request: %v", err)
	}
	defer resSuggest.Body.Close()

	var suggestRes CategorySuggestion
	if err := json.NewDecoder(resSuggest.Body).Decode(&suggestRes); err != nil {
		t.Fatalf("Failed to decode suggest response: %v", err)
	}
	if suggestRes.CategoryConfidence != 0.91 {
		t.Fatalf("Expected category_confidence 0.91, got %v", suggestRes.CategoryConfidence)
	}

	ticketReqBody := map[string]interface{}{
		"title":       "E2E Integration Failure",
		"description": "The system is down completely.",
		"priority":    "High",
		"category":    suggestRes.Category,
		"subcategory": suggestRes.Subcategory,
	}
	ticketJSON, _ := json.Marshal(ticketReqBody)
	req2, _ := http.NewRequest("POST", srv.URL+"/api/tickets", bytes.NewBuffer(ticketJSON))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Authorization", "Bearer "+loginRes.Token)

	res2, err := client.Do(req2)
	if err != nil {
		t.Fatalf("Error making POST /api/tickets request: %v", err)
	}
	defer res2.Body.Close()

	if res2.StatusCode != http.StatusCreated {
		t.Fatalf("Expected status 201 for Ticket creation, got %d", res2.StatusCode)
	}

	var ticketRes struct {
		ID         string  `json:"id"`
		Title      string  `json:"title"`
		Category   string  `json:"category"`
		AssignedTo *string `json:"assigned_to"`
	}
	if err := json.NewDecoder(res2.Body).Decode(&ticketRes); err != nil {
		t.Fatalf("Failed to decode ticket response: %v", err)
	}

	if ticketRes.Title != "E2E Integration Failure" {
		t.Errorf("Expected ticket title 'E2E Integration Failure', got '%s'", ticketRes.Title)
	}
	if ticketRes.Category != "Software" {
		t.Errorf("Expected ticket category 'Software' (from ML Mock), got '%s'", ticketRes.Category)
	}
	if ticketRes.AssignedTo != nil {
		t.Errorf("Expected ticket to be unassigned initially, got %v", ticketRes.AssignedTo)
	}

	reqAssign, _ := http.NewRequest("PUT", srv.URL+"/api/tickets/"+ticketRes.ID+"/assign", nil)
	reqAssign.Header.Set("Authorization", "Bearer "+loginRes.Token)
	resAssign, err := client.Do(reqAssign)
	if err != nil {
		t.Fatalf("Error making PUT /api/tickets/{id}/assign request: %v", err)
	}
	defer resAssign.Body.Close()

	if resAssign.StatusCode != http.StatusOK {
		t.Fatalf("Expected status 200 for Ticket assign, got %d", resAssign.StatusCode)
	}

	reqResolve, _ := http.NewRequest("PUT", srv.URL+"/api/tickets/"+ticketRes.ID+"/resolve", nil)
	reqResolve.Header.Set("Authorization", "Bearer "+loginRes.Token)
	resResolve, err := client.Do(reqResolve)
	if err != nil {
		t.Fatalf("Error making PUT /api/tickets/{id}/resolve request: %v", err)
	}
	defer resResolve.Body.Close()

	if resResolve.StatusCode != http.StatusOK {
		t.Fatalf("Expected status 200 for Ticket resolve, got %d", resResolve.StatusCode)
	}

	t.Log("E2E API Test passed perfectly!")
}
