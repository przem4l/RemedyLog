package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/blob"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"go.uber.org/mock/gomock"
)

func TestHandlerAttachmentsGet(t *testing.T) {
	ticketID := uuid.New()
	userID := uuid.New()
	testUserClient := database.User{ID: userID, Role: "client"}

	cases := []struct {
		name          string
		user          database.User
		ticketIDParam string
		setupMocks    func(db *dbmock.MockQuerier)
		expectedCode  int
	}{
		{
			name:          "Invalid Ticket UUID",
			user:          testUserClient,
			ticketIDParam: "invalid-uuid",
			setupMocks:    func(db *dbmock.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
		},
		{
			name:          "Ticket Not Found",
			user:          testUserClient,
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name:          "Ticket Lookup DB Error",
			user:          testUserClient,
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, errors.New("db down")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name:          "Foreign ticket gets 404 like a missing ticket",
			user:          testUserClient,
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: uuid.New(), // different user
				}, nil).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name:          "Success",
			user:          testUserClient,
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: userID,
				}, nil).Times(1)
				db.EXPECT().GetAttachmentsForTicket(gomock.Any(), ticketID).Return([]database.TicketAttachment{
					{
						ID:        uuid.New(),
						TicketID:  ticketID,
						UserID:    userID,
						FileName:  "test.png",
						FileUrl:   "/uploads/test.png",
						MimeType:  "image/png",
						SizeBytes: 1024,
						CreatedAt: time.Now(),
					},
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB}

			req := httptest.NewRequest("GET", "/api/tickets/"+tc.ticketIDParam+"/attachments", nil)
			req.SetPathValue("id", tc.ticketIDParam)
			rec := httptest.NewRecorder()

			cfg.handlerAttachmentsGet(rec, req, tc.user)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestHandlerAttachmentFile(t *testing.T) {
	attachmentID := uuid.New()
	ticketID := uuid.New()
	userID := uuid.New()
	otherUser := uuid.New()
	testUser := database.User{ID: userID, Role: "client"}

	cases := []struct {
		name         string
		setupMocks   func(db *dbmock.MockQuerier)
		expectedCode int
	}{
		{
			name: "Foreign ticket gets 404 like a missing attachment",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetAttachmentById(gomock.Any(), attachmentID).Return(database.TicketAttachment{
					ID:       attachmentID,
					TicketID: ticketID,
					FileUrl:  "/uploads/test.png",
					FileName: "test.png",
					MimeType: "image/png",
				}, nil).Times(1)
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: otherUser,
				}, nil).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name: "Attachment Not Found",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetAttachmentById(gomock.Any(), attachmentID).Return(database.TicketAttachment{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name: "Stored path that reduces to .. is an invalid path",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetAttachmentById(gomock.Any(), attachmentID).Return(database.TicketAttachment{
					ID: attachmentID, TicketID: ticketID, FileUrl: "/uploads/..", FileName: "x.png", MimeType: "image/png",
				}, nil).Times(1)
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{ID: ticketID, UserID: userID}, nil).Times(1)
			},
			expectedCode: http.StatusBadRequest,
		},
		{
			name: "Attachment Lookup DB Error",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetAttachmentById(gomock.Any(), attachmentID).Return(database.TicketAttachment{}, errors.New("db down")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB}

			req := httptest.NewRequest("GET", "/api/attachments/"+attachmentID.String()+"/file", nil)
			req.SetPathValue("id", attachmentID.String())
			rec := httptest.NewRecorder()

			cfg.handlerAttachmentFile(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestSafeUploadPath(t *testing.T) {
	path, err := safeUploadPath("/uploads/abc.png")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if filepath.Base(path) != "abc.png" {
		t.Fatalf("unexpected path: %q", path)
	}

	path, err = safeUploadPath("/uploads/../etc/passwd")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if filepath.Base(path) != "passwd" {
		t.Fatalf("expected basename passwd, got %q", path)
	}
	root := filepath.Clean("./uploads")
	if path != root && !strings.HasPrefix(path, root+string(os.PathSeparator)) {
		t.Fatalf("path escaped uploads: %q", path)
	}
}

func TestHandlerAttachmentsCreateValidation(t *testing.T) {
	ticketID := uuid.New()
	userID := uuid.New()
	testUserClient := database.User{ID: userID, Role: "client"}

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	testDB := dbmock.NewMockQuerier(ctrl)
	testDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
		ID:     ticketID,
		UserID: userID,
	}, nil).Times(1)
	testDB.EXPECT().GetGlobalSetting(gomock.Any(), "MAX_UPLOAD_SIZE_BYTES").Return("5242880", nil).Times(1)

	cfg := &apiConfig{DB: testDB}

	req := httptest.NewRequest("POST", "/api/tickets/"+ticketID.String()+"/attachments", bytes.NewReader([]byte("invalid body")))
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()

	cfg.handlerAttachmentsCreate(rec, req, testUserClient)

	if rec.Code == http.StatusOK {
		t.Errorf("Expected failure code for non-multipart body, got %d", rec.Code)
	}
}

func TestHandlerAttachmentsCreateBeforeAssign(t *testing.T) {
	ticketID := uuid.New()
	mid := database.User{ID: uuid.New(), Role: "mid"}
	ctrl := gomock.NewController(t)
	db := dbmock.NewMockQuerier(ctrl)
	db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
		ID:     ticketID,
		UserID: uuid.New(),
		Title:  "Inbox",
	}, nil)
	cfg := &apiConfig{DB: db}

	req := httptest.NewRequest("POST", "/api/tickets/"+ticketID.String()+"/attachments", nil)
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()
	cfg.handlerAttachmentsCreate(rec, req, mid)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d body %s", rec.Code, rec.Body.String())
	}
}

func TestHandlerAttachmentsCreateFailClosedLimit(t *testing.T) {
	ticketID := uuid.New()
	userID := uuid.New()
	testUser := database.User{ID: userID, Role: "client"}

	cases := []struct {
		name         string
		setupMocks   func(db *dbmock.MockQuerier)
		expectedCode int
	}{
		{
			name: "Missing limit setting",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: userID,
				}, nil).Times(1)
				db.EXPECT().GetGlobalSetting(gomock.Any(), "MAX_UPLOAD_SIZE_BYTES").Return("", sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name: "Invalid limit value",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: userID,
				}, nil).Times(1)
				db.EXPECT().GetGlobalSetting(gomock.Any(), "MAX_UPLOAD_SIZE_BYTES").Return("not-a-number", nil).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name: "DB error loading limit",
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: userID,
				}, nil).Times(1)
				db.EXPECT().GetGlobalSetting(gomock.Any(), "MAX_UPLOAD_SIZE_BYTES").Return("", errors.New("db down")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB}

			req := httptest.NewRequest("POST", "/api/tickets/"+ticketID.String()+"/attachments", bytes.NewReader([]byte("unused")))
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerAttachmentsCreate(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestFailedAttachLeavesCreatedTicket(t *testing.T) {
	userID := uuid.New()
	ticketID := uuid.New()
	user := database.User{ID: userID, Role: "client"}
	ticket := database.Ticket{
		ID:          ticketID,
		Title:       "Printer jam",
		Description: "stuck",
		Category:    "Hardware",
		UserID:      userID,
	}

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	db := dbmock.NewMockQuerier(ctrl)
	db.EXPECT().GetVIPRoutingForClient(gomock.Any(), gomock.Any()).Return(database.VipRouting{}, sql.ErrNoRows).AnyTimes()
	db.EXPECT().GetSLAHours(gomock.Any(), gomock.Any()).Return(int32(24), nil).AnyTimes()
	expectDefaultBusinessHours(db)
	db.EXPECT().GetAllRoutingRules(gomock.Any()).Return([]database.RoutingRule{}, nil).AnyTimes()
	db.EXPECT().CreateTicket(gomock.Any(), gomock.Any()).Return(ticket, nil).Times(1)
	db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
	db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(ticket, nil).Times(2)
	db.EXPECT().GetGlobalSetting(gomock.Any(), "MAX_UPLOAD_SIZE_BYTES").Return("5242880", nil).Times(1)

	cfg := &apiConfig{
		DB:     db,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	createBody, err := json.Marshal(map[string]string{
		"title":       ticket.Title,
		"description": ticket.Description,
		"category":    ticket.Category,
	})
	if err != nil {
		t.Fatalf("marshal create body: %v", err)
	}
	createReq := httptest.NewRequest(http.MethodPost, "/api/tickets", bytes.NewReader(createBody))
	createRec := httptest.NewRecorder()
	cfg.handlerTicketsCreate(createRec, createReq, user)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status %d, want 201. Body: %s", createRec.Code, createRec.Body.String())
	}

	attachReq := httptest.NewRequest(http.MethodPost, "/api/tickets/"+ticketID.String()+"/attachments", bytes.NewReader([]byte("not multipart")))
	attachReq.SetPathValue("id", ticketID.String())
	attachRec := httptest.NewRecorder()
	cfg.handlerAttachmentsCreate(attachRec, attachReq, user)
	if attachRec.Code < 400 {
		t.Fatalf("attach status %d, want 4xx/5xx. Body: %s", attachRec.Code, attachRec.Body.String())
	}

	getReq := httptest.NewRequest(http.MethodGet, "/api/tickets/"+ticketID.String(), nil)
	getReq.SetPathValue("id", ticketID.String())
	getRec := httptest.NewRecorder()
	cfg.handlerTicketsGetByID(getRec, getReq, user)
	if getRec.Code != http.StatusOK {
		t.Fatalf("get status %d, want 200. Body: %s", getRec.Code, getRec.Body.String())
	}
}

// TestHandlerAttachmentFileHeaders pins the download headers: always nosniff,
// Content-Disposition built by mime.FormatMediaType from a sanitized name,
// inline only for the allowed image types.
func TestHandlerAttachmentFileHeaders(t *testing.T) {
	owner := database.User{ID: uuid.New(), Role: "client"}
	store := blob.NewDirStore(t.TempDir())
	if err := store.Put(t.Context(), "obj.png", strings.NewReader("png-bytes")); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name            string
		fileName        string
		mimeType        string
		wantType        string
		wantDisposition string // parsed disposition type
		wantFileName    string // parsed filename; "" = no filename parameter
	}{
		{"plain png", "photo.png", "image/png", "image/png", "inline", "photo.png"},
		{"quote", `a"b.png`, "image/png", "image/png", "inline", `a"b.png`},
		{"CRLF header injection", "a\r\nSet-Cookie: x=1.png", "image/jpeg", "image/jpeg", "inline", "aSet-Cookie: x=1.png"},
		{"unicode", "zdjęcie łąka.webp", "image/webp", "image/webp", "inline", "zdjęcie łąka.webp"},
		{"path traversal", "../../etc/passwd", "image/png", "image/png", "inline", "passwd"},
		{"windows path", `C:\Users\x\photo.png`, "image/png", "image/png", "inline", "photo.png"},
		{"only a path", "../", "image/png", "image/png", "inline", ""},
		{"legacy html row", "page.html", "text/html", "application/octet-stream", "attachment", "page.html"},
		{"legacy svg row", "x.svg", "image/svg+xml", "application/octet-stream", "attachment", "x.svg"},
		{"empty stored mime", "x.bin", "", "application/octet-stream", "attachment", "x.bin"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			db := dbmock.NewMockQuerier(ctrl)
			attachmentID, ticketID := uuid.New(), uuid.New()
			db.EXPECT().GetAttachmentById(gomock.Any(), attachmentID).Return(database.TicketAttachment{
				ID: attachmentID, TicketID: ticketID, FileUrl: "/uploads/obj.png",
				FileName: tc.fileName, MimeType: tc.mimeType, SizeBytes: 9,
			}, nil)
			db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{ID: ticketID, UserID: owner.ID}, nil)
			cfg := &apiConfig{DB: db, Blobs: store}

			req := httptest.NewRequest("GET", "/api/attachments/"+attachmentID.String()+"/file", nil)
			req.SetPathValue("id", attachmentID.String())
			rec := httptest.NewRecorder()
			cfg.handlerAttachmentFile(rec, req, owner)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
			}
			h := rec.Header()
			if got := h.Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q", got)
			}
			if got := h.Get("Content-Type"); got != tc.wantType {
				t.Errorf("Content-Type = %q, want %q", got, tc.wantType)
			}
			raw := h.Get("Content-Disposition")
			if strings.ContainsAny(raw, "\r\n") {
				t.Fatalf("Content-Disposition contains CR/LF: %q", raw)
			}
			disposition, params, err := mime.ParseMediaType(raw)
			if err != nil {
				t.Fatalf("Content-Disposition %q does not parse: %v", raw, err)
			}
			if disposition != tc.wantDisposition {
				t.Errorf("disposition = %q, want %q (%q)", disposition, tc.wantDisposition, raw)
			}
			if got := params["filename"]; got != tc.wantFileName {
				t.Errorf("filename = %q, want %q (%q)", got, tc.wantFileName, raw)
			}
		})
	}
}

// cancelOnPutStore stores blobs in a DirStore, cancels the request context
// once the blob is written (the client went away or the request timed out),
// and records the context error seen by Delete.
type cancelOnPutStore struct {
	*blob.DirStore
	cancel       context.CancelFunc
	deleteCtxErr error
	deleted      bool
}

func (s *cancelOnPutStore) Put(ctx context.Context, key string, r io.Reader) error {
	err := s.DirStore.Put(ctx, key, r)
	s.cancel()
	return err
}

func (s *cancelOnPutStore) Delete(ctx context.Context, key string) error {
	s.deleted = true
	s.deleteCtxErr = ctx.Err()
	return s.DirStore.Delete(ctx, key)
}

// TestHandlerAttachmentsCreateCleanupOutlivesRequest: when the request
// context ends after the blob was written and the row is not, the blob is
// still deleted.
func TestHandlerAttachmentsCreateCleanupOutlivesRequest(t *testing.T) {
	ticketID := uuid.New()
	user := database.User{ID: uuid.New(), Role: "client"}
	ctrl := gomock.NewController(t)
	db := dbmock.NewMockQuerier(ctrl)
	db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{ID: ticketID, UserID: user.ID}, nil)
	db.EXPECT().GetGlobalSetting(gomock.Any(), "MAX_UPLOAD_SIZE_BYTES").Return("4096", nil)
	db.EXPECT().LockTicketForAttachment(gomock.Any(), ticketID).DoAndReturn(
		func(ctx context.Context, _ uuid.UUID) (database.LockTicketForAttachmentRow, error) {
			return database.LockTicketForAttachmentRow{}, ctx.Err()
		})

	dir := t.TempDir()
	reqCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := &cancelOnPutStore{DirStore: blob.NewDirStore(dir), cancel: cancel}
	cfg := &apiConfig{DB: db, runTx: passthroughTx(db), Blobs: store}

	raw, ct := multipartFiles(filePart{"attachment", "a.png", pngBytes})
	req := httptest.NewRequest(http.MethodPost, "/api/tickets/"+ticketID.String()+"/attachments", bytes.NewReader(raw)).WithContext(reqCtx)
	req.Header.Set("Content-Type", ct)
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()
	cfg.handlerAttachmentsCreate(rec, req, user)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body %s", rec.Code, rec.Body.String())
	}
	if !store.deleted {
		t.Fatal("blob of the refused upload was not deleted")
	}
	if store.deleteCtxErr != nil {
		t.Fatalf("Delete ran on an ended context: %v", store.deleteCtxErr)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("blob dir has %d files, want 0", len(left))
	}
}
