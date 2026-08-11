package mlclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/przem4l/remedylog/internal/requestid"
)

func TestCategorizeTicket(t *testing.T) {
	t.Parallel()

	var gotRequestID string
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/ml/categorize" {
			t.Errorf("Expected path '/api/ml/categorize', got: %s", r.URL.Path)
		}
		gotRequestID = r.Header.Get(requestid.Header)
		w.WriteHeader(http.StatusOK)
		subcat := "Printer"
		res := CategorizeResponse{
			Category:    "Hardware",
			Subcategory: &subcat,
		}
		json.NewEncoder(w).Encode(res)
	}))
	defer mockServer.Close()

	client := NewClient(mockServer.URL)
	ctx := requestid.WithContext(context.Background(), "corr-id-42")

	response, err := client.CategorizeTicket(ctx, "Printer is broken", "Help")
	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}

	if response.Category != "Hardware" {
		t.Errorf("Expected category 'Hardware', got '%s'", response.Category)
	}
	if response.Subcategory == nil || *response.Subcategory != "Printer" {
		t.Errorf("Expected subcategory 'Printer', got something else")
	}
	if gotRequestID != "corr-id-42" {
		t.Errorf("Expected X-Request-ID 'corr-id-42', got %q", gotRequestID)
	}
}

func TestCategorizeTicket_ServerError(t *testing.T) {
	t.Parallel()

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockServer.Close()

	client := NewClient(mockServer.URL)

	_, err := client.CategorizeTicket(context.Background(), "Test", "Test")
	if err == nil {
		t.Fatal("Expected an error due to 500 status, got none")
	}
}

func TestCategorizeTicket_OmitsRequestIDWhenAbsent(t *testing.T) {
	t.Parallel()

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(requestid.Header) != "" {
			t.Errorf("expected empty X-Request-ID, got %q", r.Header.Get(requestid.Header))
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(CategorizeResponse{Category: "Other"})
	}))
	defer mockServer.Close()

	client := NewClient(mockServer.URL)
	if _, err := client.CategorizeTicket(context.Background(), "x", "y"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
