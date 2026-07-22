package mlclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCategorizeTicket(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/ml/categorize" {
			t.Errorf("Expected path '/api/ml/categorize', got: %s", r.URL.Path)
		}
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

	response, err := client.CategorizeTicket(context.Background(), "Printer is broken", "Help")
	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}

	if response.Category != "Hardware" {
		t.Errorf("Expected category 'Hardware', got '%s'", response.Category)
	}
	if response.Subcategory == nil || *response.Subcategory != "Printer" {
		t.Errorf("Expected subcategory 'Printer', got something else")
	}
}

func TestCategorizeTicket_ServerError(t *testing.T) {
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
