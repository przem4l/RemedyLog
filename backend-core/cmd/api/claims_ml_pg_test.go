package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/przem4l/remedylog/internal/mlclient"
)

// TestClaimsMLOutagePG pins the ML isolation claims (README "Category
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
