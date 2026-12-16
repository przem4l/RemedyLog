package main

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/blob"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"go.uber.org/mock/gomock"
	"golang.org/x/crypto/bcrypt"
)

// TestAPISecurityHeaders: every /api response, through the real router,
// carries the security headers, without breaking the attachment download's
// own type and disposition.
func TestAPISecurityHeaders(t *testing.T) {
	ctrl := gomock.NewController(t)
	db := dbmock.NewMockQuerier(ctrl)
	store := blob.NewDirStore(t.TempDir())
	if err := store.Put(t.Context(), "obj.png", strings.NewReader("png-bytes")); err != nil {
		t.Fatal(err)
	}
	cfg := &apiConfig{
		DB:        db,
		runTx:     passthroughTx(db),
		Blobs:     store,
		JWTSecret: "headers-test-secret",
		Logger:    slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}
	router := cfg.SetupRouter()

	hash, err := bcrypt.GenerateFromPassword([]byte("Rightpass1!"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	owner := database.User{ID: uuid.New(), Email: "owner@example.test", Role: "client", HashedPassword: string(hash)}
	attachmentID, ticketID := uuid.New(), uuid.New()
	db.EXPECT().GetUserByEmail(gomock.Any(), owner.Email).Return(owner, nil).AnyTimes()
	db.EXPECT().GetUserById(gomock.Any(), owner.ID).Return(owner, nil).AnyTimes()
	db.EXPECT().LockUserForUpdate(gomock.Any(), owner.ID).Return(owner, nil).AnyTimes()
	db.EXPECT().CreateRefreshToken(gomock.Any(), gomock.Any()).Return(database.RefreshToken{}, nil).AnyTimes()
	db.EXPECT().GetAttachmentById(gomock.Any(), attachmentID).Return(database.TicketAttachment{
		ID: attachmentID, TicketID: ticketID, FileUrl: "/uploads/obj.png",
		FileName: "photo.png", MimeType: "image/png", SizeBytes: 9,
	}, nil).AnyTimes()
	db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{ID: ticketID, UserID: owner.ID}, nil).AnyTimes()
	token, err := auth.MakeJWT(owner.ID, 0, cfg.JWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"Cache-Control":           "no-store",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
	}
	cases := []struct {
		name     string
		method   string
		path     string
		body     string
		bearer   bool
		wantCode int
		wantType string
	}{
		{"JSON route", http.MethodGet, "/api/password-policy", "", false, http.StatusOK, "application/json"},
		{"login success", http.MethodPost, "/api/login", `{"email":"owner@example.test","password":"Rightpass1!"}`, false, http.StatusOK, "application/json"},
		{"login failure", http.MethodPost, "/api/login", `{"email":"owner@example.test","password":"wrong"}`, false, http.StatusUnauthorized, "application/json"},
		{"unknown API path", http.MethodGet, "/api/nope", "", false, http.StatusNotFound, ""},
		{"attachment file", http.MethodGet, "/api/attachments/" + attachmentID.String() + "/file", "", true, http.StatusOK, "image/png"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			if tc.bearer {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d; %s", rec.Code, tc.wantCode, rec.Body.String())
			}
			for k, v := range want {
				if got := rec.Header().Get(k); got != v {
					t.Errorf("%s = %q, want %q", k, got, v)
				}
			}
			if tc.wantType != "" && !strings.HasPrefix(rec.Header().Get("Content-Type"), tc.wantType) {
				t.Errorf("Content-Type = %q, want %s", rec.Header().Get("Content-Type"), tc.wantType)
			}
		})
	}

	t.Run("attachment keeps its disposition and body", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/attachments/"+attachmentID.String()+"/file", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if got := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "inline") {
			t.Errorf("Content-Disposition = %q, want inline", got)
		}
		if rec.Body.String() != "png-bytes" {
			t.Errorf("body = %q", rec.Body.String())
		}
	})
}
