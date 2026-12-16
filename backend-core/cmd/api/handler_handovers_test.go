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
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"go.uber.org/mock/gomock"
)

func TestHandlerHandoversCreate(t *testing.T) {
	testUser := database.User{
		ID:   uuid.New(),
		Role: "senior",
	}
	targetUserID := uuid.New()
	ticketID := uuid.New()

	cases := []struct {
		name         string
		reqBody      map[string]interface{}
		setupMocks   func(db *dbmock.MockQuerier)
		expectedCode int
	}{
		{
			name: "Success",
			reqBody: map[string]interface{}{
				"to_user": targetUserID.String(),
				"reason":  "I am going on vacation",
			},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:         ticketID,
					Status:     "Open",
					AssignedTo: uuid.NullUUID{UUID: testUser.ID, Valid: true},
				}, nil).Times(1)

				db.EXPECT().GetUserById(gomock.Any(), targetUserID).Return(database.User{
					ID:   targetUserID,
					Role: "junior",
				}, nil).Times(1)

				db.EXPECT().GetRoleLimitByRole(gomock.Any(), gomock.Any()).Return(database.RoleSetting{
					MaxConcurrentTickets: 3,
				}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(1), nil).Times(1)

				db.EXPECT().CreateHandover(gomock.Any(), gomock.Any()).Return(database.TicketHandover{
					ID:       uuid.New(),
					TicketID: ticketID,
					ToUser:   targetUserID,
					Status:   "Pending",
				}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusCreated,
		},
		{
			name: "Fails Because Target User Limit Reached",
			reqBody: map[string]interface{}{
				"to_user": targetUserID.String(),
				"reason":  "Please take this",
			},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:         ticketID,
					Status:     "Open",
					AssignedTo: uuid.NullUUID{UUID: testUser.ID, Valid: true},
				}, nil).Times(1)

				db.EXPECT().GetUserById(gomock.Any(), targetUserID).Return(database.User{
					ID:   targetUserID,
					Role: "junior",
				}, nil).Times(1)

				db.EXPECT().GetRoleLimitByRole(gomock.Any(), gomock.Any()).Return(database.RoleSetting{
					MaxConcurrentTickets: 3,
				}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(3), nil).Times(1)
			},
			expectedCode: http.StatusConflict, // cap exceeded is 409 on every assignment path
		},
		{
			name: "Fails Closed When Role Limit Lookup Errors",
			reqBody: map[string]interface{}{
				"to_user": targetUserID.String(),
			},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:         ticketID,
					Status:     "Open",
					AssignedTo: uuid.NullUUID{UUID: testUser.ID, Valid: true},
				}, nil).Times(1)

				db.EXPECT().GetUserById(gomock.Any(), targetUserID).Return(database.User{
					ID:   targetUserID,
					Role: "junior",
				}, nil).Times(1)

				db.EXPECT().GetRoleLimitByRole(gomock.Any(), gomock.Any()).Return(database.RoleSetting{}, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name: "Fails Because Ticket Not Owned By User",
			reqBody: map[string]interface{}{
				"to_user": targetUserID.String(),
			},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:         ticketID,
					Status:     "Open",
					AssignedTo: uuid.NullUUID{UUID: uuid.New(), Valid: true},
				}, nil).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
		{
			name: "Fails When Ticket Is Closed",
			reqBody: map[string]interface{}{
				"to_user": targetUserID.String(),
			},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:         ticketID,
					Status:     "Closed",
					AssignedTo: uuid.NullUUID{UUID: testUser.ID, Valid: true},
				}, nil).Times(1)
			},
			expectedCode: http.StatusConflict,
		},
		{
			name: "Fails When Ticket Is Suspended",
			reqBody: map[string]interface{}{
				"to_user": targetUserID.String(),
			},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:          ticketID,
					Status:      "Open",
					IsSuspended: true,
					AssignedTo:  uuid.NullUUID{UUID: testUser.ID, Valid: true},
				}, nil).Times(1)
			},
			expectedCode: http.StatusConflict,
		},
		{
			name: "Fails When Target User Missing",
			reqBody: map[string]interface{}{
				"to_user": targetUserID.String(),
			},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:         ticketID,
					Status:     "Open",
					AssignedTo: uuid.NullUUID{UUID: testUser.ID, Valid: true},
				}, nil).Times(1)
				db.EXPECT().GetUserById(gomock.Any(), targetUserID).Return(database.User{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			db := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(db)

			cfg := &apiConfig{DB: db}

			bodyBytes, _ := json.Marshal(tc.reqBody)
			req := httptest.NewRequest("POST", "/api/tickets/"+ticketID.String()+"/handover", bytes.NewReader(bodyBytes))
			req.SetPathValue("id", ticketID.String())

			rec := httptest.NewRecorder()
			cfg.handlerHandoversCreate(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}

func TestHandlerHandoversRespond(t *testing.T) {
	toUser := database.User{ID: uuid.New(), Role: "junior"}
	fromUserID := uuid.New()
	handoverID := uuid.New()
	ticketID := uuid.New()
	pending := database.TicketHandover{
		ID:       handoverID,
		TicketID: ticketID,
		FromUser: fromUserID,
		ToUser:   toUser.ID,
		Status:   "Pending",
	}

	cases := []struct {
		name         string
		reqBody      map[string]string
		setupMocks   func(db *dbmock.MockQuerier)
		expectedCode int
	}{
		{
			name:    "Accept Clears Suspend",
			reqBody: map[string]string{"status": "Accepted"},
			setupMocks: func(db *dbmock.MockQuerier) {
				deadline := time.Now().Add(2 * time.Hour)
				db.EXPECT().GetHandover(gomock.Any(), handoverID).Return(pending, nil).Times(1)
				db.EXPECT().UpdateHandoverStatus(gomock.Any(), database.UpdateHandoverStatusParams{
					ID:     handoverID,
					Status: "Accepted",
				}).Return(database.TicketHandover{ID: handoverID, Status: "Accepted"}, nil).Times(1)
				db.EXPECT().LockUserForUpdate(gomock.Any(), toUser.ID).Return(toUser, nil).Times(1)
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 3}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).Times(1)
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:          ticketID,
					AssignedTo:  uuid.NullUUID{UUID: fromUserID, Valid: true},
					IsSuspended: true,
					SuspendedAt: sql.NullTime{Time: time.Now().Add(-2 * time.Hour), Valid: true},
					SlaDeadline: sql.NullTime{Time: deadline, Valid: true},
				}, nil).Times(2) // early terminal check, then again after the assignee lock
				expectDefaultBusinessHours(db)
				db.EXPECT().TransferAssignedTicket(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ interface{}, arg database.TransferAssignedTicketParams) (database.Ticket, error) {
						if !arg.SlaDeadline.Valid {
							t.Error("expected SlaDeadline to be preserved on handover accept")
						}
						if arg.FromUser.UUID != fromUserID || !arg.FromUser.Valid {
							t.Errorf("expected transfer from current owner, got %v", arg.FromUser)
						}
						if arg.AssignedTo.UUID != toUser.ID {
							t.Errorf("expected transfer to acceptor, got %v", arg.AssignedTo)
						}
						return database.Ticket{ID: ticketID, SlaDeadline: arg.SlaDeadline}, nil
					},
				).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name:    "Accept Not Pending",
			reqBody: map[string]string{"status": "Accepted"},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetHandover(gomock.Any(), handoverID).Return(pending, nil).Times(1)
				// The transfer runs first; the status compare-and-set then
				// fails and the transaction rolls the transfer back.
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:          ticketID,
					Status:      "Open",
					AssignedTo:  uuid.NullUUID{UUID: fromUserID, Valid: true},
					SlaDeadline: sql.NullTime{Time: time.Now().Add(time.Hour), Valid: true},
				}, nil).Times(2) // early terminal check, then again after the assignee lock
				db.EXPECT().LockUserForUpdate(gomock.Any(), toUser.ID).Return(toUser, nil).Times(1)
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 3}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).Times(1)
				expectDefaultBusinessHours(db)
				db.EXPECT().TransferAssignedTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{ID: ticketID}, nil).Times(1)
				db.EXPECT().UpdateHandoverStatus(gomock.Any(), gomock.Any()).Return(database.TicketHandover{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusConflict,
		},
		{
			name:    "Accept Ticket Owner Changed",
			reqBody: map[string]string{"status": "Accepted"},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetHandover(gomock.Any(), handoverID).Return(pending, nil).Times(1)
				db.EXPECT().LockUserForUpdate(gomock.Any(), toUser.ID).Return(toUser, nil).Times(1)
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 3}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).Times(1)
				// Read before and after the assignee lock, and again to tell a
				// resolved ticket from a changed assignee when the transfer
				// matches no row.
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:          ticketID,
					Status:      "Open",
					SlaDeadline: sql.NullTime{Time: time.Now().Add(time.Hour), Valid: true},
				}, nil).Times(3)
				expectDefaultBusinessHours(db)
				db.EXPECT().TransferAssignedTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusConflict,
		},
		{
			name:    "Reject",
			reqBody: map[string]string{"status": "Rejected"},
			setupMocks: func(db *dbmock.MockQuerier) {
				db.EXPECT().GetHandover(gomock.Any(), handoverID).Return(pending, nil).Times(1)
				db.EXPECT().UpdateHandoverStatus(gomock.Any(), database.UpdateHandoverStatusParams{
					ID:     handoverID,
					Status: "Rejected",
				}).Return(database.TicketHandover{ID: handoverID, Status: "Rejected"}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			db := dbmock.NewMockQuerier(ctrl)
			tc.setupMocks(db)
			cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), runTx: passthroughTx(db)}

			bodyBytes, _ := json.Marshal(tc.reqBody)
			req := httptest.NewRequest("POST", "/api/handovers/"+handoverID.String()+"/respond", bytes.NewReader(bodyBytes))
			req.SetPathValue("id", handoverID.String())
			rec := httptest.NewRecorder()

			cfg.handlerHandoversRespond(rec, req, toUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestHandlerHandoversAdminReassignPreservesSLA(t *testing.T) {
	admin := database.User{ID: uuid.New(), Role: "senior"}
	fromUserID := uuid.New()
	targetUser := database.User{ID: uuid.New(), Role: "junior"}
	handoverID := uuid.New()
	ticketID := uuid.New()
	deadline := time.Now().Add(3 * time.Hour)

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	db := dbmock.NewMockQuerier(ctrl)
	cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), runTx: passthroughTx(db)}

	db.EXPECT().GetHandover(gomock.Any(), handoverID).Return(database.TicketHandover{
		ID:       handoverID,
		TicketID: ticketID,
		FromUser: fromUserID,
		ToUser:   uuid.New(),
		Status:   "Pending",
	}, nil).Times(1)
	db.EXPECT().UpdateHandoverStatusAdmin(gomock.Any(), database.UpdateHandoverStatusAdminParams{
		Status: "Cancelled",
		ID:     handoverID,
	}).Return(database.TicketHandover{ID: handoverID, Status: "Cancelled"}, nil).Times(1)
	// Once to validate the target as staff; the transaction reads the role
	// from the locked row.
	db.EXPECT().GetUserById(gomock.Any(), targetUser.ID).Return(targetUser, nil).Times(1)
	db.EXPECT().LockUserForUpdate(gomock.Any(), targetUser.ID).Return(targetUser, nil).Times(1)
	db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 5}, nil).Times(1)
	db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).Times(1)
	db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
		ID:          ticketID,
		AssignedTo:  uuid.NullUUID{UUID: fromUserID, Valid: true},
		SlaDeadline: sql.NullTime{Time: deadline, Valid: true},
	}, nil).Times(2) // early terminal check, then again after the assignee lock
	expectDefaultBusinessHours(db)
	db.EXPECT().TransferAssignedTicket(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, arg database.TransferAssignedTicketParams) (database.Ticket, error) {
			if !arg.SlaDeadline.Valid {
				t.Error("expected SlaDeadline to be preserved on admin reassign")
			}
			if arg.FromUser.UUID != fromUserID {
				t.Errorf("expected transfer from handover sender, got %v", arg.FromUser)
			}
			if arg.AssignedTo.UUID != targetUser.ID {
				t.Errorf("expected transfer to target user, got %v", arg.AssignedTo)
			}
			return database.Ticket{ID: ticketID, SlaDeadline: arg.SlaDeadline}, nil
		},
	).Times(1)
	db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)

	bodyBytes, _ := json.Marshal(map[string]interface{}{
		"action":         "reassign",
		"target_user_id": targetUser.ID.String(),
	})
	req := httptest.NewRequest("PUT", "/api/handovers/"+handoverID.String()+"/admin_resolve", bytes.NewReader(bodyBytes))
	req.SetPathValue("id", handoverID.String())
	rec := httptest.NewRecorder()

	cfg.handlerHandoversAdminResolve(rec, req, admin)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d. Body: %s", http.StatusOK, rec.Code, rec.Body.String())
	}
}

// TestHandoverAcceptSuspensionChangedKeepsPending: when the transfer misses
// only because suspended_at changed after the deadline was computed, the
// accept answers 409 "changed meanwhile" and never touches the handover row,
// so the rolled-back transaction leaves it Pending.
func TestHandoverAcceptSuspensionChangedKeepsPending(t *testing.T) {
	toUser := database.User{ID: uuid.New(), Role: "junior"}
	fromUserID := uuid.New()
	handoverID := uuid.New()
	ticketID := uuid.New()
	running := database.Ticket{
		ID:          ticketID,
		Status:      ticketStatusOpen,
		AssignedTo:  uuid.NullUUID{UUID: fromUserID, Valid: true},
		SlaDeadline: sql.NullTime{Time: time.Now().Add(time.Hour), Valid: true},
	}
	suspended := running
	suspended.IsSuspended = true
	suspended.SuspendedAt = sql.NullTime{Time: time.Now(), Valid: true}

	ctrl := gomock.NewController(t)
	db := dbmock.NewMockQuerier(ctrl)
	txDB := dbmock.NewMockQuerier(ctrl)
	expectDefaultBusinessHours(db)
	db.EXPECT().GetHandover(gomock.Any(), handoverID).Return(database.TicketHandover{
		ID: handoverID, TicketID: ticketID, FromUser: fromUserID, ToUser: toUser.ID, Status: handoverStatusPending,
	}, nil)
	txDB.EXPECT().LockUserForUpdate(gomock.Any(), toUser.ID).Return(toUser, nil)
	txDB.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 3}, nil)
	txDB.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil)
	// Reads up to and including the transfer see a running ticket; the
	// re-read after the miss sees it suspended by its owner meanwhile.
	txDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(running, nil).MinTimes(1).MaxTimes(2)
	txDB.EXPECT().TransferAssignedTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, sql.ErrNoRows)
	txDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(suspended, nil)
	txDB.EXPECT().UpdateHandoverStatus(gomock.Any(), gomock.Any()).Times(0)

	txCalls := 0
	cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), runTx: countingTx(txDB, &txCalls)}
	body, _ := json.Marshal(map[string]string{"status": handoverStatusAccepted})
	req := httptest.NewRequest("POST", "/api/handovers/"+handoverID.String()+"/respond", bytes.NewReader(body))
	req.SetPathValue("id", handoverID.String())
	rec := httptest.NewRecorder()
	cfg.handlerHandoversRespond(rec, req, toUser)

	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), msgTicketChanged) {
		t.Fatalf("got %d %s, want 409 %q", rec.Code, rec.Body.String(), msgTicketChanged)
	}
	if txCalls != 1 {
		t.Fatalf("transaction runs = %d, want 1", txCalls)
	}
}

// TestHandoverAcceptTxErrorMapping: the assignee row is read only by the
// lock, so a target deleted meanwhile is 404 "user not found". When the
// transfer misses, the diagnosis re-read tells a vanished ticket (409
// assignment changed) from a database failure (500).
func TestHandoverAcceptTxErrorMapping(t *testing.T) {
	toUser := database.User{ID: uuid.New(), Role: "junior"}
	fromUserID := uuid.New()
	handoverID := uuid.New()
	ticketID := uuid.New()
	running := database.Ticket{
		ID:          ticketID,
		Status:      ticketStatusOpen,
		AssignedTo:  uuid.NullUUID{UUID: fromUserID, Valid: true},
		SlaDeadline: sql.NullTime{Time: time.Now().Add(time.Hour), Valid: true},
	}
	transferMiss := func(diagErr error) func(txDB *dbmock.MockQuerier) {
		return func(txDB *dbmock.MockQuerier) {
			gomock.InOrder(
				txDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(running, nil),
				txDB.EXPECT().LockUserForUpdate(gomock.Any(), toUser.ID).Return(toUser, nil),
				txDB.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 3}, nil),
				txDB.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil),
				txDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(running, nil),
				txDB.EXPECT().TransferAssignedTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, sql.ErrNoRows),
				txDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, diagErr),
			)
		}
	}

	cases := []struct {
		name     string
		setup    func(txDB *dbmock.MockQuerier)
		wantCode int
		wantBody string
	}{
		{
			name: "assignee row gone at lock is 404",
			setup: func(txDB *dbmock.MockQuerier) {
				gomock.InOrder(
					txDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(running, nil),
					txDB.EXPECT().LockUserForUpdate(gomock.Any(), toUser.ID).Return(database.User{}, sql.ErrNoRows),
				)
			},
			wantCode: http.StatusNotFound,
			wantBody: errUserNotFound.Error(),
		},
		{
			name:     "ticket gone at diagnosis is assignment changed",
			setup:    transferMiss(sql.ErrNoRows),
			wantCode: http.StatusConflict,
			wantBody: "no longer assigned to the handover sender",
		},
		{
			name:     "database error at diagnosis is 500",
			setup:    transferMiss(errors.New("connection reset")),
			wantCode: http.StatusInternalServerError,
			wantBody: "Couldn't accept handover",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			db := dbmock.NewMockQuerier(ctrl)
			txDB := dbmock.NewMockQuerier(ctrl)
			expectDefaultBusinessHours(db)
			db.EXPECT().GetHandover(gomock.Any(), handoverID).Return(database.TicketHandover{
				ID: handoverID, TicketID: ticketID, FromUser: fromUserID, ToUser: toUser.ID, Status: handoverStatusPending,
			}, nil)
			tc.setup(txDB)
			txDB.EXPECT().UpdateHandoverStatus(gomock.Any(), gomock.Any()).Times(0)

			txCalls := 0
			cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), runTx: countingTx(txDB, &txCalls)}
			body, _ := json.Marshal(map[string]string{"status": handoverStatusAccepted})
			req := httptest.NewRequest("POST", "/api/handovers/"+handoverID.String()+"/respond", bytes.NewReader(body))
			req.SetPathValue("id", handoverID.String())
			rec := httptest.NewRecorder()
			cfg.handlerHandoversRespond(rec, req, toUser)

			if rec.Code != tc.wantCode || !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Fatalf("got %d %s, want %d containing %q", rec.Code, rec.Body.String(), tc.wantCode, tc.wantBody)
			}
			if txCalls != 1 {
				t.Fatalf("transaction runs = %d, want 1", txCalls)
			}
		})
	}
}
