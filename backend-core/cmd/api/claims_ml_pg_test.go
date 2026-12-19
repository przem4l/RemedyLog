package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/przem4l/remedylog/internal/mlclient"
)

// TestClaimsMLOutagePG pins the ML isolation claims (docs/usage.md "Category
// suggest", docs/architecture.md §9): when the ML service fails or is
// unreachable, the suggestion endpoint answers 503, and ticket create still
// succeeds without calling ML at all.
func TestClaimsMLOutagePG(t *testing.T) {
	e := newPGEnv(t)
	client := e.user("client")

	var calls atomic.Int32
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(failing.Close)

	suggest := map[string]any{"title": "Printer jam", "description": "The printer on floor 2 jams."}

	t.Run("ML answers 500", func(t *testing.T) {
		e.cfg.MLClient = mlclient.NewClient(failing.URL)
		claimsStep(t, e, "POST", "/api/tickets/suggest-category", client, suggest, http.StatusServiceUnavailable)
		if got := calls.Load(); got != 1 {
			t.Fatalf("ML calls after suggest = %d, want 1", got)
		}
		claimsCreateTicket(t, e, client, "Hardware", "Printer")
		if got := calls.Load(); got != 1 {
			t.Fatalf("ticket create called ML: calls = %d, want 1", got)
		}
	})

	t.Run("ML unreachable", func(t *testing.T) {
		gone := httptest.NewServer(http.NotFoundHandler())
		url := gone.URL
		gone.Close()
		e.cfg.MLClient = mlclient.NewClient(url)
		claimsStep(t, e, "POST", "/api/tickets/suggest-category", client, suggest, http.StatusServiceUnavailable)
		claimsCreateTicket(t, e, client, "Other", "")
	})
}

// TestClaimsMLSuggestionCreatePG: the category and subcategory the ML
// service suggests come back from the suggest endpoint and, posted as is,
// are stored on the new ticket.
func TestClaimsMLSuggestionCreatePG(t *testing.T) {
	e := newPGEnv(t)
	client := e.user("client")

	ml := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"category": "Software", "category_confidence": 0.91,
			"subcategory": "Word", "subcategory_confidence": 0.55,
		})
	}))
	t.Cleanup(ml.Close)
	e.cfg.MLClient = mlclient.NewClient(ml.URL)

	out := claimsStep(t, e, "POST", "/api/tickets/suggest-category", client,
		map[string]any{"title": "Word crashes", "description": "Word closes on save."}, http.StatusOK)
	var got CategorySuggestion
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode suggestion: %v", err)
	}
	if got.Category != "Software" || got.Subcategory == nil || *got.Subcategory != "Word" || got.CategoryConfidence != 0.91 {
		t.Fatalf("suggestion = %+v, want Software/Word at 0.91", got)
	}

	tk := claimsCreateTicket(t, e, client, got.Category, *got.Subcategory)
	stored := e.load(tk.ID)
	if stored.Category != "Software" || stored.Subcategory.String != "Word" {
		t.Fatalf("stored category = %q/%q, want Software/Word", stored.Category, stored.Subcategory.String)
	}
}
