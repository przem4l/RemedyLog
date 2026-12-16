package main

import (
	"context"
	"database/sql"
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

// TestHandlerTicketsRestoreCapInTx proves the restore cap check runs on the
// transaction's Querier: the assignee lock, the count, the restore, and the
// unassign all reach txDB inside one runner call, never cfg.DB.
func TestHandlerTicketsRestoreCapInTx(t *testing.T) {
	owner := database.User{ID: uuid.New(), Role: "client"}
	tech := database.User{ID: uuid.New(), Role: "junior"}
	ticketID := uuid.New()
	now := time.Now()
	trashed := database.Ticket{
		ID:          ticketID,
		UserID:      owner.ID,
		Status:      ticketStatusOpen,
		AssignedTo:  uuid.NullUUID{UUID: tech.ID, Valid: true},
		IsSuspended: true,
		SuspendedAt: sql.NullTime{Time: now.Add(-time.Hour), Valid: true},
		SlaDeadline: sql.NullTime{Time: now.Add(3 * time.Hour), Valid: true},
		DeletedAt:   sql.NullTime{Time: now, Valid: true},
	}
	live := trashed
	live.DeletedAt = sql.NullTime{}

	cases := []struct {
		name         string
		active       int64
		wantUnassign bool
		wantAudits   int
	}{
		{"at cap restores unassigned", 3, true, 2},
		{"under cap restores assigned", 2, false, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			db := dbmock.NewMockQuerier(ctrl)
			txDB := dbmock.NewMockQuerier(ctrl)
			expectDefaultBusinessHours(db)
			db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(trashed, nil)
			db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(tc.wantAudits)

			calls := []any{
				txDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(trashed, nil),
				txDB.EXPECT().LockUserForUpdate(gomock.Any(), tech.ID).Return(tech, nil),
				txDB.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{RoleName: "junior", MaxConcurrentTickets: 3}, nil),
				txDB.EXPECT().GetActiveTicketsCount(gomock.Any(), uuid.NullUUID{UUID: tech.ID, Valid: true}).Return(tc.active, nil),
				txDB.EXPECT().RestoreTicket(gomock.Any(), ticketID).Return(live, nil),
			}
			if tc.wantUnassign {
				calls = append(calls, txDB.EXPECT().UnassignTicketAdmin(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, arg database.UnassignTicketAdminParams) (database.Ticket, error) {
						// The deadline value itself is pinned by TestRestoreRespectsCapPG
						// against real business-hours settings.
						if arg.ID != ticketID || !arg.SlaDeadline.Valid || arg.ExpectedSuspendedAt != trashed.SuspendedAt {
							t.Errorf("unassign params = %+v, want ticket %v, a recomputed deadline, and suspended_at %v", arg, ticketID, trashed.SuspendedAt)
						}
						out := live
						out.AssignedTo = uuid.NullUUID{}
						out.IsSuspended = false
						out.SuspendedAt = sql.NullTime{}
						out.SlaDeadline = arg.SlaDeadline
						return out, nil
					}))
			}
			gomock.InOrder(calls...)

			txCalls := 0
			cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), runTx: countingTx(txDB, &txCalls)}
			req := httptest.NewRequest(http.MethodPut, "/api/tickets/"+ticketID.String()+"/restore", nil)
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()
			cfg.handlerTicketsRestore(rec, req, owner)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
			}
			if txCalls != 1 {
				t.Fatalf("transaction runs = %d, want 1", txCalls)
			}
		})
	}
}

// TestRestoreTicketTxGuards pins how restoreTicketTx treats surprises inside
// its transaction: a restored row whose assignee or terminal state differs
// from the row the cap check ran on rolls back with 409; a missing assignee
// user restores unassigned; a missing role_settings row is a server error,
// not a reason to unassign.
func TestRestoreTicketTxGuards(t *testing.T) {
	owner := database.User{ID: uuid.New(), Role: "client"}
	tech := database.User{ID: uuid.New(), Role: "junior"}
	ticketID := uuid.New()
	now := time.Now()
	trashed := database.Ticket{
		ID:          ticketID,
		UserID:      owner.ID,
		Status:      ticketStatusOpen,
		AssignedTo:  uuid.NullUUID{UUID: tech.ID, Valid: true},
		SlaDeadline: sql.NullTime{Time: now.Add(3 * time.Hour), Valid: true},
		DeletedAt:   sql.NullTime{Time: now, Valid: true},
	}
	live := trashed
	live.DeletedAt = sql.NullTime{}
	underCap := func(txDB *dbmock.MockQuerier) {
		txDB.EXPECT().LockUserForUpdate(gomock.Any(), tech.ID).Return(tech, nil)
		txDB.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{RoleName: "junior", MaxConcurrentTickets: 3}, nil)
		txDB.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil)
	}

	cases := []struct {
		name       string
		setup      func(txDB *dbmock.MockQuerier)
		wantCode   int
		wantBody   string
		wantAudits int
	}{
		{
			name: "restored row has another assignee",
			setup: func(txDB *dbmock.MockQuerier) {
				underCap(txDB)
				moved := live
				moved.AssignedTo = uuid.NullUUID{UUID: uuid.New(), Valid: true}
				txDB.EXPECT().RestoreTicket(gomock.Any(), ticketID).Return(moved, nil)
			},
			wantCode: http.StatusConflict,
			wantBody: msgTicketChanged,
		},
		{
			name: "restored row became terminal",
			setup: func(txDB *dbmock.MockQuerier) {
				underCap(txDB)
				solved := live
				solved.Status = ticketStatusSolved
				txDB.EXPECT().RestoreTicket(gomock.Any(), ticketID).Return(solved, nil)
			},
			wantCode: http.StatusConflict,
			wantBody: msgTicketChanged,
		},
		{
			name: "missing role_settings row is a server error",
			setup: func(txDB *dbmock.MockQuerier) {
				txDB.EXPECT().LockUserForUpdate(gomock.Any(), tech.ID).Return(tech, nil)
				txDB.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{}, sql.ErrNoRows)
			},
			wantCode: http.StatusInternalServerError,
		},
		{
			name: "missing assignee user restores unassigned",
			setup: func(txDB *dbmock.MockQuerier) {
				txDB.EXPECT().LockUserForUpdate(gomock.Any(), tech.ID).Return(database.User{}, sql.ErrNoRows)
				txDB.EXPECT().RestoreTicket(gomock.Any(), ticketID).Return(live, nil)
				txDB.EXPECT().UnassignTicketAdmin(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, arg database.UnassignTicketAdminParams) (database.Ticket, error) {
						out := live
						out.AssignedTo = uuid.NullUUID{}
						out.SlaDeadline = arg.SlaDeadline
						return out, nil
					})
			},
			wantCode:   http.StatusOK,
			wantAudits: 2,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			db := dbmock.NewMockQuerier(ctrl)
			txDB := dbmock.NewMockQuerier(ctrl)
			expectDefaultBusinessHours(db)
			db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(trashed, nil)
			db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(tc.wantAudits)
			txDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(trashed, nil)
			tc.setup(txDB)

			txCalls := 0
			cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), runTx: countingTx(txDB, &txCalls)}
			req := httptest.NewRequest(http.MethodPut, "/api/tickets/"+ticketID.String()+"/restore", nil)
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()
			cfg.handlerTicketsRestore(rec, req, owner)

			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.wantCode, rec.Body.String())
			}
			if tc.wantBody != "" && !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Fatalf("body = %s, want %q", rec.Body.String(), tc.wantBody)
			}
			if txCalls != 1 {
				t.Fatalf("transaction runs = %d, want 1", txCalls)
			}
		})
	}
}
