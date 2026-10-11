package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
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
		setupMocks    func(db *database.MockQuerier)
		expectedCode  int
	}{
		{
			name:          "Invalid Ticket UUID",
			user:          testUserClient,
			ticketIDParam: "invalid-uuid",
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
		},
		{
			name:          "Ticket Not Found",
			user:          testUserClient,
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name:          "Ticket Lookup DB Error",
			user:          testUserClient,
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, errors.New("db down")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name:          "Forbidden (No Access)",
			user:          testUserClient,
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: uuid.New(), // different user
				}, nil).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
		{
			name:          "Success",
			user:          testUserClient,
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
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

			testDB := database.NewMockQuerier(ctrl)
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
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Forbidden (No Access)",
			setupMocks: func(db *database.MockQuerier) {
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
			expectedCode: http.StatusForbidden,
		},
		{
			name: "Attachment Not Found",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAttachmentById(gomock.Any(), attachmentID).Return(database.TicketAttachment{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name: "Attachment Lookup DB Error",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAttachmentById(gomock.Any(), attachmentID).Return(database.TicketAttachment{}, errors.New("db down")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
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

	testDB := database.NewMockQuerier(ctrl)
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
	db := database.NewMockQuerier(ctrl)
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
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Missing limit setting",
			setupMocks: func(db *database.MockQuerier) {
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
			setupMocks: func(db *database.MockQuerier) {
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
			setupMocks: func(db *database.MockQuerier) {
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

			testDB := database.NewMockQuerier(ctrl)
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
	db := database.NewMockQuerier(ctrl)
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
