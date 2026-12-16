package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"github.com/przem4l/remedylog/internal/mlclient"
	"go.uber.org/mock/gomock"
)

// TestTicketCreateRejectsUnknownCategory: create validates category and
// subcategory against the canonical catalog before touching the database.
func TestTicketCreateRejectsUnknownCategory(t *testing.T) {
	cases := []struct {
		name string
		body map[string]any
	}{
		{"unknown category", map[string]any{"category": "Plumbing"}},
		{"category with wrong case", map[string]any{"category": "hardware"}},
		{"subcategory of another category", map[string]any{"category": "Hardware", "subcategory": "VPN"}},
		{"unknown subcategory", map[string]any{"category": "Software", "subcategory": "Photoshop"}},
		{"Other has no subcategories", map[string]any{"category": "Other", "subcategory": "Printer"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			// No expectations: any database call fails the test.
			db := dbmock.NewMockQuerier(ctrl)
			cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
			tc.body["title"] = "T"
			tc.body["description"] = "D"
			b, _ := json.Marshal(tc.body)
			rec := httptest.NewRecorder()
			cfg.handlerTicketsCreate(rec, httptest.NewRequest(http.MethodPost, "/api/tickets", bytes.NewReader(b)), database.User{ID: uuid.New(), Role: "client"})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}

// TestSuggestCategoryMLInput runs the real ML HTTP client against a stub, so
// the truncation and error mapping are checked on the wire.
func TestSuggestCategoryMLInput(t *testing.T) {
	suggest := func(t *testing.T, mlURL string, title, description string) *httptest.ResponseRecorder {
		t.Helper()
		cfg := &apiConfig{MLClient: mlclient.NewClient(mlURL), Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
		b, _ := json.Marshal(map[string]string{"title": title, "description": description})
		rec := httptest.NewRecorder()
		cfg.handlerTicketsSuggestCategory(rec, httptest.NewRequest(http.MethodPost, "/api/tickets/suggest-category", bytes.NewReader(b)), database.User{ID: uuid.New()})
		return rec
	}

	t.Run("long input reaches ML truncated by runes", func(t *testing.T) {
		var got struct{ Title, Description string }
		stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&got)
			_ = json.NewEncoder(w).Encode(map[string]any{"category": "Hardware", "category_confidence": 0.9})
		}))
		defer stub.Close()

		rec := suggest(t, stub.URL, strings.Repeat("ż", 300), strings.Repeat("é", 4100))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if n := utf8.RuneCountInString(got.Title); n != 255 || !utf8.ValidString(got.Title) {
			t.Errorf("ML title = %d runes (valid UTF-8: %v), want 255", n, utf8.ValidString(got.Title))
		}
		if n := utf8.RuneCountInString(got.Description); n != 4000 || !utf8.ValidString(got.Description) {
			t.Errorf("ML description = %d runes (valid UTF-8: %v), want 4000", n, utf8.ValidString(got.Description))
		}
	})

	t.Run("blank after trimming is 400 without calling ML", func(t *testing.T) {
		stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("ML was called")
		}))
		defer stub.Close()
		for _, in := range [][2]string{{" \t ", "Cannot connect"}, {"No wifi", " \n "}} {
			if rec := suggest(t, stub.URL, in[0], in[1]); rec.Code != http.StatusBadRequest {
				t.Fatalf("title %q description %q: status = %d, want 400", in[0], in[1], rec.Code)
			}
		}
	})

	t.Run("ML 5xx is 503", func(t *testing.T) {
		stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer stub.Close()
		if rec := suggest(t, stub.URL, "No wifi", "Cannot connect"); rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}
	})

	t.Run("ML unreachable is 503", func(t *testing.T) {
		stub := httptest.NewServer(http.NotFoundHandler())
		url := stub.URL
		stub.Close()
		if rec := suggest(t, url, "No wifi", "Cannot connect"); rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}
	})
}
