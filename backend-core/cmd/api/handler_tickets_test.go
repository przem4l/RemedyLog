package main

import (
	"bytes"
	"context"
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
	"github.com/przem4l/remedylog/internal/blob"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/mlclient"
	"go.uber.org/mock/gomock"
)

func expectDefaultBusinessHours(db *database.MockQuerier) {
	db.EXPECT().GetBusinessHoursSettings(gomock.Any()).Return(nil, nil).AnyTimes()
}

func TestHandlerTicketsCreate(t *testing.T) {
	testUser := database.User{ID: uuid.New()}

	cases := []struct {
		name          string
		reqBody       interface{}
		setupMocks    func(db *database.MockQuerier, ml *mlclient.MockMLClient)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name: "Success",
			reqBody: map[string]interface{}{
				"title":       "Test printer",
				"description": "Not working",
				"category":    "Hardware",
			},
			setupMocks: func(db *database.MockQuerier, ml *mlclient.MockMLClient) {
				db.EXPECT().GetVIPRoutingForClient(gomock.Any(), gomock.Any()).Return(database.VipRouting{}, sql.ErrNoRows).AnyTimes()
				db.EXPECT().GetSLAHours(gomock.Any(), gomock.Any()).Return(int32(24), nil).AnyTimes()
				expectDefaultBusinessHours(db)
				db.EXPECT().GetAllRoutingRules(gomock.Any()).Return([]database.RoutingRule{}, nil).AnyTimes()

				db.EXPECT().CreateTicket(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx interface{}, arg database.CreateTicketParams) (database.Ticket, error) {
					return database.Ticket{
						ID:          uuid.New(),
						Title:       arg.Title,
						Description: arg.Description,
						Category:    arg.Category,
						UserID:      testUser.ID,
					}, nil
				}).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusCreated,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resTicket Ticket
				if err := json.NewDecoder(rec.Body).Decode(&resTicket); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if resTicket.Category != "Hardware" {
					t.Errorf("Expected category Hardware, got %s", resTicket.Category)
				}
			},
		},
		{
			name: "Create Ticket Success (Other Category)",
			reqBody: map[string]interface{}{
				"title":       "Test printer",
				"description": "Not working",
				"category":    "Other",
			},
			setupMocks: func(db *database.MockQuerier, ml *mlclient.MockMLClient) {
				db.EXPECT().GetVIPRoutingForClient(gomock.Any(), gomock.Any()).Return(database.VipRouting{}, sql.ErrNoRows).AnyTimes()
				db.EXPECT().GetSLAHours(gomock.Any(), gomock.Any()).Return(int32(24), nil).AnyTimes()
				expectDefaultBusinessHours(db)
				db.EXPECT().GetAllRoutingRules(gomock.Any()).Return([]database.RoutingRule{}, nil).AnyTimes()

				db.EXPECT().CreateTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{
					ID:          uuid.New(),
					Title:       "Test printer",
					Description: "Not working",
					Category:    "Other",
					UserID:      testUser.ID,
				}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusCreated,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resTicket Ticket
				if err := json.NewDecoder(rec.Body).Decode(&resTicket); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if resTicket.Category != "Other" {
					t.Errorf("Expected fallback category Other, got %s", resTicket.Category)
				}
			},
		},

		{
			name: "Empty Title",
			reqBody: map[string]interface{}{
				"description": "Not working",
			},
			setupMocks:    func(db *database.MockQuerier, ml *mlclient.MockMLClient) {},
			expectedCode:  http.StatusBadRequest,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name: "Invalid Priority",
			reqBody: map[string]interface{}{
				"title":       "Test printer",
				"description": "Not working",
				"priority":    "SuperHigh",
				"category":    "Hardware",
			},
			setupMocks: func(db *database.MockQuerier, ml *mlclient.MockMLClient) {
				db.EXPECT().GetVIPRoutingForClient(gomock.Any(), gomock.Any()).Return(database.VipRouting{}, sql.ErrNoRows).AnyTimes()
			},
			expectedCode:  http.StatusBadRequest,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name: "DB Error",
			reqBody: map[string]interface{}{
				"title":       "Test printer",
				"description": "Not working",
				"category":    "Hardware",
			},
			setupMocks: func(db *database.MockQuerier, ml *mlclient.MockMLClient) {
				db.EXPECT().GetVIPRoutingForClient(gomock.Any(), gomock.Any()).Return(database.VipRouting{}, sql.ErrNoRows).AnyTimes()
				db.EXPECT().GetSLAHours(gomock.Any(), gomock.Any()).Return(int32(24), nil).AnyTimes()
				expectDefaultBusinessHours(db)
				db.EXPECT().GetAllRoutingRules(gomock.Any()).Return([]database.RoutingRule{}, nil).AnyTimes()

				db.EXPECT().CreateTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, errors.New("db error")).Times(1)
			},
			expectedCode:  http.StatusInternalServerError,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name: "Auto-Routing Match",
			reqBody: map[string]interface{}{
				"title":       "Issue with network",
				"description": "No internet",
				"category":    "Hardware",
			},
			setupMocks: func(db *database.MockQuerier, ml *mlclient.MockMLClient) {
				db.EXPECT().GetVIPRoutingForClient(gomock.Any(), gomock.Any()).Return(database.VipRouting{}, sql.ErrNoRows).AnyTimes()
				db.EXPECT().GetSLAHours(gomock.Any(), gomock.Any()).Return(int32(24), nil).AnyTimes()
				expectDefaultBusinessHours(db)

				targetUUID := uuid.New()
				db.EXPECT().GetAllRoutingRules(gomock.Any()).Return([]database.RoutingRule{
					{
						Category: "Hardware",
						Subcategory: sql.NullString{
							Valid: false,
						},
						AssignedTo: targetUUID,
					},
				}, nil).Times(1)

				db.EXPECT().GetUserById(gomock.Any(), targetUUID).Return(database.User{ID: targetUUID, Role: "senior"}, nil).AnyTimes()
				db.EXPECT().LockUserForUpdate(gomock.Any(), targetUUID).Return(database.User{ID: targetUUID, Role: "senior"}, nil).AnyTimes()
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), gomock.Any()).Return(database.RoleSetting{
					MaxConcurrentTickets: 10,
				}, nil).AnyTimes()
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).AnyTimes()

				db.EXPECT().CreateTicket(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx interface{}, arg database.CreateTicketParams) (database.Ticket, error) {
					if !arg.AssignedTo.Valid {
						t.Errorf("Expected ticket to be assigned, but AssignedTo is invalid")
					} else if arg.AssignedTo.UUID != targetUUID {
						t.Errorf("Expected ticket to be assigned to %v, got %v", targetUUID, arg.AssignedTo.UUID)
					}
					return database.Ticket{
						ID:          uuid.New(),
						Title:       arg.Title,
						Description: arg.Description,
						Category:    arg.Category,
						UserID:      testUser.ID,
						AssignedTo:  arg.AssignedTo,
					}, nil
				}).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(2)
			},
			expectedCode: http.StatusCreated,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resTicket Ticket
				if err := json.NewDecoder(rec.Body).Decode(&resTicket); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if resTicket.AssignedTo == nil {
					t.Errorf("Expected ticket to be auto-routed and assigned in response")
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			mockML := mlclient.NewMockMLClient(ctrl)

			tc.setupMocks(testDB, mockML)

			cfg := &apiConfig{
				DB:       testDB,
				MLClient: mockML,
				Logger:   slog.New(slog.NewJSONHandler(io.Discard, nil)),
				runTx:    passthroughTx(testDB),
			}

			var bodyBytes []byte
			if str, ok := tc.reqBody.(string); ok {
				bodyBytes = []byte(str)
			} else {
				bodyBytes, _ = json.Marshal(tc.reqBody)
			}

			req := httptest.NewRequest("POST", "/api/tickets", bytes.NewReader(bodyBytes))
			rec := httptest.NewRecorder()

			cfg.handlerTicketsCreate(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}

			tc.checkResponse(t, rec)
		})
	}
}

// TestHandlerTicketsCreateAutoRouting pins the current auto-routing order in
// handlerTicketsCreate: VIP first, then routing rules in returned order, with an
// unlocked cap pre-check and a locked re-check inside the transaction.
func TestHandlerTicketsCreateAutoRouting(t *testing.T) {
	client := database.User{ID: uuid.New(), Role: "client"}
	newTech := func(role string) database.User { return database.User{ID: uuid.New(), Role: role} }

	capCheck := func(db *database.MockQuerier, u database.User, limit int32, active int64) []any {
		return []any{
			db.EXPECT().GetRoleLimitByRole(gomock.Any(), u.Role).Return(database.RoleSetting{RoleName: u.Role, MaxConcurrentTickets: limit}, nil),
			db.EXPECT().GetActiveTicketsCount(gomock.Any(), uuid.NullUUID{UUID: u.ID, Valid: true}).Return(active, nil),
		}
	}
	preCheck := func(db *database.MockQuerier, u database.User, limit int32, active int64) []any {
		calls := []any{db.EXPECT().GetUserById(gomock.Any(), u.ID).Return(u, nil)}
		return append(calls, capCheck(db, u, limit, active)...)
	}
	lockedCheck := func(db *database.MockQuerier, u database.User, limit int32, active int64) []any {
		calls := []any{
			db.EXPECT().GetUserById(gomock.Any(), u.ID).Return(u, nil),
			db.EXPECT().LockUserForUpdate(gomock.Any(), u.ID).Return(u, nil),
		}
		return append(calls, capCheck(db, u, limit, active)...)
	}
	noVIP := func(db *database.MockQuerier) any {
		return db.EXPECT().GetVIPRoutingForClient(gomock.Any(), client.ID).Return(database.VipRouting{}, sql.ErrNoRows)
	}
	vipFor := func(db *database.MockQuerier, tech database.User) any {
		return db.EXPECT().GetVIPRoutingForClient(gomock.Any(), client.ID).Return(database.VipRouting{ClientID: client.ID, TechnicianID: tech.ID}, nil)
	}
	rules := func(db *database.MockQuerier, rr ...database.RoutingRule) any {
		return db.EXPECT().GetAllRoutingRules(gomock.Any()).Return(rr, nil)
	}
	rule := func(category, subcategory string, assignee database.User) database.RoutingRule {
		r := database.RoutingRule{ID: uuid.New(), Category: category, AssignedTo: assignee.ID}
		if subcategory != "" {
			r.Subcategory = sql.NullString{String: subcategory, Valid: true}
		}
		return r
	}
	assigned := func(u database.User) uuid.NullUUID { return uuid.NullUUID{UUID: u.ID, Valid: true} }

	vipTech := newTech("mid")
	ruleA := newTech("junior")
	ruleB := newTech("senior")
	other := newTech("mid")
	subTech := newTech("senior")

	cases := []struct {
		name       string
		body       map[string]any
		ordered    func(db, txDB *database.MockQuerier) []any
		wantAssign uuid.NullUUID
		wantTx     bool
		wantAudits int
	}{
		{
			name: "(a) VIP technician under cap is assigned and rules are not read",
			body: map[string]any{"title": "T", "description": "D", "category": "Hardware"},
			ordered: func(db, txDB *database.MockQuerier) []any {
				calls := []any{vipFor(db, vipTech)}
				calls = append(calls, preCheck(db, vipTech, 5, 4)...)
				return append(calls, lockedCheck(txDB, vipTech, 5, 4)...)
			},
			wantAssign: assigned(vipTech),
			wantTx:     true,
			wantAudits: 2,
		},
		{
			name: "(b) VIP technician at cap falls through to routing rules",
			body: map[string]any{"title": "T", "description": "D", "category": "Hardware"},
			ordered: func(db, txDB *database.MockQuerier) []any {
				calls := []any{vipFor(db, vipTech)}
				calls = append(calls, preCheck(db, vipTech, 5, 5)...)
				calls = append(calls, rules(db, rule("Hardware", "", ruleB)))
				calls = append(calls, preCheck(db, ruleB, 10, 0)...)
				return append(calls, lockedCheck(txDB, ruleB, 10, 0)...)
			},
			wantAssign: assigned(ruleB),
			wantTx:     true,
			wantAudits: 2,
		},
		{
			name: "VIP technician missing falls through to routing rules",
			body: map[string]any{"title": "T", "description": "D", "category": "Hardware"},
			ordered: func(db, txDB *database.MockQuerier) []any {
				calls := []any{
					vipFor(db, vipTech),
					db.EXPECT().GetUserById(gomock.Any(), vipTech.ID).Return(database.User{}, sql.ErrNoRows),
					rules(db, rule("Hardware", "", ruleB)),
				}
				calls = append(calls, preCheck(db, ruleB, 10, 0)...)
				return append(calls, lockedCheck(txDB, ruleB, 10, 0)...)
			},
			wantAssign: assigned(ruleB),
			wantTx:     true,
			wantAudits: 2,
		},
		{
			name: "(c) first matching rule assignee at cap uses the next matching rule",
			body: map[string]any{"title": "T", "description": "D", "category": "Hardware"},
			ordered: func(db, txDB *database.MockQuerier) []any {
				calls := []any{noVIP(db), rules(db, rule("Hardware", "", ruleA), rule("Hardware", "", ruleB))}
				calls = append(calls, preCheck(db, ruleA, 3, 3)...)
				calls = append(calls, preCheck(db, ruleB, 10, 2)...)
				return append(calls, lockedCheck(txDB, ruleB, 10, 2)...)
			},
			wantAssign: assigned(ruleB),
			wantTx:     true,
			wantAudits: 2,
		},
		{
			name: "(d) missing rule assignee is skipped",
			body: map[string]any{"title": "T", "description": "D", "category": "Hardware"},
			ordered: func(db, txDB *database.MockQuerier) []any {
				calls := []any{
					noVIP(db),
					rules(db, rule("Hardware", "", ruleA), rule("Hardware", "", ruleB)),
					db.EXPECT().GetUserById(gomock.Any(), ruleA.ID).Return(database.User{}, sql.ErrNoRows),
				}
				calls = append(calls, preCheck(db, ruleB, 10, 0)...)
				return append(calls, lockedCheck(txDB, ruleB, 10, 0)...)
			},
			wantAssign: assigned(ruleB),
			wantTx:     true,
			wantAudits: 2,
		},
		{
			name: "(e1) category-only rule listed before the subcategory rule wins",
			body: map[string]any{"title": "T", "description": "D", "category": "Hardware", "subcategory": "  Printer  "},
			ordered: func(db, txDB *database.MockQuerier) []any {
				calls := []any{noVIP(db), rules(db,
					rule("Hardware", "Scanner", other),
					rule("Software", "", other),
					rule("Hardware", "", ruleB),
					rule("Hardware", "Printer", subTech),
				)}
				calls = append(calls, preCheck(db, ruleB, 10, 0)...)
				return append(calls, lockedCheck(txDB, ruleB, 10, 0)...)
			},
			wantAssign: assigned(ruleB),
			wantTx:     true,
			wantAudits: 2,
		},
		{
			name: "(e2) subcategory rule listed before the category-only rule wins",
			body: map[string]any{"title": "T", "description": "D", "category": "Hardware", "subcategory": "Printer"},
			ordered: func(db, txDB *database.MockQuerier) []any {
				calls := []any{noVIP(db), rules(db,
					rule("Hardware", "Printer", subTech),
					rule("Hardware", "", ruleB),
				)}
				calls = append(calls, preCheck(db, subTech, 10, 0)...)
				return append(calls, lockedCheck(txDB, subTech, 10, 0)...)
			},
			wantAssign: assigned(subTech),
			wantTx:     true,
			wantAudits: 2,
		},
		{
			name: "(e3) subcategory rule does not match a request without subcategory",
			body: map[string]any{"title": "T", "description": "D", "category": "Hardware"},
			ordered: func(db, txDB *database.MockQuerier) []any {
				return []any{noVIP(db), rules(db, rule("Hardware", "Printer", subTech))}
			},
			wantAssign: uuid.NullUUID{},
			wantTx:     false,
			wantAudits: 1,
		},
		{
			name: "(f) locked re-check at cap creates the ticket unassigned",
			body: map[string]any{"title": "T", "description": "D", "category": "Hardware"},
			ordered: func(db, txDB *database.MockQuerier) []any {
				calls := []any{noVIP(db), rules(db, rule("Hardware", "", ruleB))}
				calls = append(calls, preCheck(db, ruleB, 10, 9)...)
				return append(calls, lockedCheck(txDB, ruleB, 10, 10)...)
			},
			wantAssign: uuid.NullUUID{},
			wantTx:     true,
			wantAudits: 1,
		},
		{
			name: "(h) locked re-check sees the assignee demoted to client and creates the ticket unassigned",
			body: map[string]any{"title": "T", "description": "D", "category": "Hardware"},
			ordered: func(db, txDB *database.MockQuerier) []any {
				calls := []any{noVIP(db), rules(db, rule("Hardware", "", ruleB))}
				calls = append(calls, preCheck(db, ruleB, 10, 0)...)
				demoted := ruleB
				demoted.Role = "client"
				// The locked row is the source of truth for the role; no cap
				// lookup may follow for a non-staff row.
				return append(calls,
					txDB.EXPECT().GetUserById(gomock.Any(), ruleB.ID).Return(ruleB, nil),
					txDB.EXPECT().LockUserForUpdate(gomock.Any(), ruleB.ID).Return(demoted, nil),
				)
			},
			wantAssign: uuid.NullUUID{},
			wantTx:     true,
			wantAudits: 1,
		},
		{
			name: "(i) rule assignee who is not staff is skipped like one at cap",
			body: map[string]any{"title": "T", "description": "D", "category": "Hardware"},
			ordered: func(db, txDB *database.MockQuerier) []any {
				demoted := database.User{ID: ruleA.ID, Role: "client"}
				calls := []any{
					noVIP(db),
					rules(db, rule("Hardware", "", ruleA), rule("Hardware", "", ruleB)),
					db.EXPECT().GetUserById(gomock.Any(), ruleA.ID).Return(demoted, nil),
				}
				calls = append(calls, preCheck(db, ruleB, 10, 0)...)
				return append(calls, lockedCheck(txDB, ruleB, 10, 0)...)
			},
			wantAssign: assigned(ruleB),
			wantTx:     true,
			wantAudits: 2,
		},
		{
			name: "(g) no match creates the ticket unassigned without a transaction",
			body: map[string]any{"title": "T", "description": "D", "category": "Network"},
			ordered: func(db, txDB *database.MockQuerier) []any {
				return []any{noVIP(db), rules(db, rule("Hardware", "", ruleB), rule("Software", "", ruleA))}
			},
			wantAssign: uuid.NullUUID{},
			wantTx:     false,
			wantAudits: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			db := database.NewMockQuerier(ctrl)

			db.EXPECT().GetSLAHours(gomock.Any(), "Low").Return(int32(24), nil).Times(1)
			expectDefaultBusinessHours(db)
			db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(tc.wantAudits)

			// The locked re-check and CreateTicket must reach the transaction's
			// Querier (txDB), not cfg.DB. Without a runner withTx fails closed,
			// so an unexpected transaction turns into a 500.
			cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
			createDB := db
			var txDB *database.MockQuerier
			txCalls := 0
			wantTxCalls := 0
			if tc.wantTx {
				txDB = database.NewMockQuerier(ctrl)
				createDB = txDB
				cfg.runTx = countingTx(txDB, &txCalls)
				wantTxCalls = 1
			}

			calls := tc.ordered(db, txDB)
			calls = append(calls, createDB.EXPECT().CreateTicket(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, arg database.CreateTicketParams) (database.Ticket, error) {
					if arg.AssignedTo != tc.wantAssign {
						t.Errorf("CreateTicket AssignedTo = %+v, want %+v", arg.AssignedTo, tc.wantAssign)
					}
					return database.Ticket{ID: uuid.New(), Title: arg.Title, UserID: arg.UserID, AssignedTo: arg.AssignedTo}, nil
				}))
			gomock.InOrder(calls...)

			body, _ := json.Marshal(tc.body)
			rec := httptest.NewRecorder()
			cfg.handlerTicketsCreate(rec, httptest.NewRequest(http.MethodPost, "/api/tickets", bytes.NewReader(body)), client)

			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusCreated, rec.Body.String())
			}
			if txCalls != wantTxCalls {
				t.Errorf("transaction runs = %d, want %d", txCalls, wantTxCalls)
			}
			var got Ticket
			if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
				t.Fatalf("decode: %v", err)
			}
			switch {
			case tc.wantAssign.Valid && (got.AssignedTo == nil || *got.AssignedTo != tc.wantAssign.UUID):
				t.Errorf("response assigned_to = %v, want %v", got.AssignedTo, tc.wantAssign.UUID)
			case !tc.wantAssign.Valid && got.AssignedTo != nil:
				t.Errorf("response assigned_to = %v, want unassigned", *got.AssignedTo)
			}
		})
	}
}

// TestHandlerTicketsCreateAutoRoutingErrors pins the HTTP mapping of auto-routing
// lookup failures in handlerTicketsCreate.
func TestHandlerTicketsCreateAutoRoutingErrors(t *testing.T) {
	client := database.User{ID: uuid.New(), Role: "client"}
	tech := database.User{ID: uuid.New(), Role: "mid"}
	boom := errors.New("boom")
	hardwareRule := []database.RoutingRule{{ID: uuid.New(), Category: "Hardware", AssignedTo: tech.ID}}
	vip := database.VipRouting{ClientID: client.ID, TechnicianID: tech.ID}

	cases := []struct {
		name        string
		ordered     func(db, txDB *database.MockQuerier) []any
		wantMsg     string
		wantTxCalls int
	}{
		{
			name: "VIP routing lookup fails",
			ordered: func(db, txDB *database.MockQuerier) []any {
				return []any{db.EXPECT().GetVIPRoutingForClient(gomock.Any(), client.ID).Return(database.VipRouting{}, boom)}
			},
			wantMsg: "Couldn't load VIP routing",
		},
		{
			name: "VIP technician lookup fails",
			ordered: func(db, txDB *database.MockQuerier) []any {
				return []any{
					db.EXPECT().GetVIPRoutingForClient(gomock.Any(), client.ID).Return(vip, nil),
					db.EXPECT().GetUserById(gomock.Any(), tech.ID).Return(database.User{}, boom),
				}
			},
			wantMsg: "Couldn't load VIP technician",
		},
		{
			name: "VIP technician workload check fails",
			ordered: func(db, txDB *database.MockQuerier) []any {
				return []any{
					db.EXPECT().GetVIPRoutingForClient(gomock.Any(), client.ID).Return(vip, nil),
					db.EXPECT().GetUserById(gomock.Any(), tech.ID).Return(tech, nil),
					db.EXPECT().GetRoleLimitByRole(gomock.Any(), tech.Role).Return(database.RoleSetting{}, boom),
				}
			},
			wantMsg: "Couldn't check VIP technician workload",
		},
		{
			name: "routing rules lookup fails",
			ordered: func(db, txDB *database.MockQuerier) []any {
				return []any{
					db.EXPECT().GetVIPRoutingForClient(gomock.Any(), client.ID).Return(database.VipRouting{}, sql.ErrNoRows),
					db.EXPECT().GetAllRoutingRules(gomock.Any()).Return(nil, boom),
				}
			},
			wantMsg: "Couldn't load routing rules",
		},
		{
			name: "routing assignee lookup fails",
			ordered: func(db, txDB *database.MockQuerier) []any {
				return []any{
					db.EXPECT().GetVIPRoutingForClient(gomock.Any(), client.ID).Return(database.VipRouting{}, sql.ErrNoRows),
					db.EXPECT().GetAllRoutingRules(gomock.Any()).Return(hardwareRule, nil),
					db.EXPECT().GetUserById(gomock.Any(), tech.ID).Return(database.User{}, boom),
				}
			},
			wantMsg: "Couldn't load routing assignee",
		},
		{
			name: "routing assignee workload check fails",
			ordered: func(db, txDB *database.MockQuerier) []any {
				return []any{
					db.EXPECT().GetVIPRoutingForClient(gomock.Any(), client.ID).Return(database.VipRouting{}, sql.ErrNoRows),
					db.EXPECT().GetAllRoutingRules(gomock.Any()).Return(hardwareRule, nil),
					db.EXPECT().GetUserById(gomock.Any(), tech.ID).Return(tech, nil),
					db.EXPECT().GetRoleLimitByRole(gomock.Any(), tech.Role).Return(database.RoleSetting{MaxConcurrentTickets: 5}, nil),
					db.EXPECT().GetActiveTicketsCount(gomock.Any(), uuid.NullUUID{UUID: tech.ID, Valid: true}).Return(int64(0), boom),
				}
			},
			wantMsg: "Couldn't check routing assignee workload",
		},
		{
			name: "locked re-check fails inside the transaction",
			ordered: func(db, txDB *database.MockQuerier) []any {
				return []any{
					db.EXPECT().GetVIPRoutingForClient(gomock.Any(), client.ID).Return(database.VipRouting{}, sql.ErrNoRows),
					db.EXPECT().GetAllRoutingRules(gomock.Any()).Return(hardwareRule, nil),
					db.EXPECT().GetUserById(gomock.Any(), tech.ID).Return(tech, nil),
					db.EXPECT().GetRoleLimitByRole(gomock.Any(), tech.Role).Return(database.RoleSetting{MaxConcurrentTickets: 5}, nil),
					db.EXPECT().GetActiveTicketsCount(gomock.Any(), uuid.NullUUID{UUID: tech.ID, Valid: true}).Return(int64(0), nil),
					txDB.EXPECT().GetUserById(gomock.Any(), tech.ID).Return(tech, nil),
					txDB.EXPECT().LockUserForUpdate(gomock.Any(), tech.ID).Return(database.User{}, boom),
				}
			},
			wantMsg:     "Couldn't create ticket",
			wantTxCalls: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			db := database.NewMockQuerier(ctrl)
			db.EXPECT().GetSLAHours(gomock.Any(), "Low").Return(int32(24), nil).Times(1)
			expectDefaultBusinessHours(db)
			// Locked re-check calls are expected on txDB only, so a re-check
			// against cfg.DB or outside the runner fails the mock.
			txDB := database.NewMockQuerier(ctrl)
			gomock.InOrder(tc.ordered(db, txDB)...)
			txCalls := 0
			cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), runTx: countingTx(txDB, &txCalls)}

			body, _ := json.Marshal(map[string]any{"title": "T", "description": "D", "category": "Hardware"})
			rec := httptest.NewRecorder()
			cfg.handlerTicketsCreate(rec, httptest.NewRequest(http.MethodPost, "/api/tickets", bytes.NewReader(body)), client)

			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
			}
			var got struct {
				Error string `json:"error"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got.Error != tc.wantMsg {
				t.Errorf("error = %q, want %q", got.Error, tc.wantMsg)
			}
			if txCalls != tc.wantTxCalls {
				t.Errorf("transaction runs = %d, want %d", txCalls, tc.wantTxCalls)
			}
		})
	}
}

// countingTx counts runner invocations and runs fn against txDB, a mock
// distinct from cfg.DB, so tests can tell transactional calls apart.
func countingTx(txDB database.Querier, calls *int) txRunner {
	return func(_ context.Context, fn func(database.Querier) error) error {
		*calls++
		return fn(txDB)
	}
}

func TestHandlerTicketsSuggestCategory(t *testing.T) {
	testUser := database.User{ID: uuid.New()}
	subcat := "Wifi"
	subConf := 0.33

	cases := []struct {
		name          string
		reqBody       interface{}
		setupML       func(ml *mlclient.MockMLClient)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name: "Success passes ML confidence",
			reqBody: map[string]string{
				"title":       "No wifi",
				"description": "Cannot connect",
			},
			setupML: func(ml *mlclient.MockMLClient) {
				ml.EXPECT().CategorizeTicket(gomock.Any(), "No wifi", "Cannot connect").Return(mlclient.CategorizeResponse{
					Category:              "Network",
					Subcategory:           &subcat,
					CategoryConfidence:    0.72,
					SubcategoryConfidence: &subConf,
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var got CategorySuggestion
				if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if got.Category != "Network" || got.Subcategory == nil || *got.Subcategory != "Wifi" {
					t.Errorf("unexpected suggestion: %+v", got)
				}
				if got.CategoryConfidence != 0.72 {
					t.Errorf("category_confidence: got %v", got.CategoryConfidence)
				}
				if got.SubcategoryConfidence == nil || *got.SubcategoryConfidence != 0.33 {
					t.Errorf("subcategory_confidence: got %v", got.SubcategoryConfidence)
				}
			},
		},
		{
			name: "Other omits subcategory confidence",
			reqBody: map[string]string{
				"title":       "Budget",
				"description": "Need Q3 numbers",
			},
			setupML: func(ml *mlclient.MockMLClient) {
				ml.EXPECT().CategorizeTicket(gomock.Any(), "Budget", "Need Q3 numbers").Return(mlclient.CategorizeResponse{
					Category:           "Other",
					CategoryConfidence: 0.18,
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				body := rec.Body.Bytes()
				if bytes.Contains(body, []byte("subcategory_confidence")) {
					t.Errorf("expected omitted subcategory_confidence, got %s", body)
				}
				var got CategorySuggestion
				if err := json.Unmarshal(body, &got); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if got.Category != "Other" || got.CategoryConfidence != 0.18 {
					t.Errorf("unexpected suggestion: %+v", got)
				}
			},
		},
		{
			name:          "Empty title",
			reqBody:       map[string]string{"description": "x"},
			setupML:       func(ml *mlclient.MockMLClient) {},
			expectedCode:  http.StatusBadRequest,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name: "ML error",
			reqBody: map[string]string{
				"title":       "No wifi",
				"description": "Cannot connect",
			},
			setupML: func(ml *mlclient.MockMLClient) {
				ml.EXPECT().CategorizeTicket(gomock.Any(), gomock.Any(), gomock.Any()).Return(
					mlclient.CategorizeResponse{}, errors.New("ml down"),
				).Times(1)
			},
			expectedCode:  http.StatusServiceUnavailable, // ML failure is 503; create never depends on ML
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			mockML := mlclient.NewMockMLClient(ctrl)
			tc.setupML(mockML)

			cfg := &apiConfig{
				MLClient: mockML,
				Logger:   slog.New(slog.NewJSONHandler(io.Discard, nil)),
			}

			bodyBytes, _ := json.Marshal(tc.reqBody)
			req := httptest.NewRequest("POST", "/api/tickets/suggest-category", bytes.NewReader(bodyBytes))
			rec := httptest.NewRecorder()
			cfg.handlerTicketsSuggestCategory(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
			tc.checkResponse(t, rec)
		})
	}
}

func TestHandlerTicketsGet(t *testing.T) {
	clientID := uuid.New()
	juniorID := uuid.New()
	seniorID := uuid.New()
	otherID := uuid.New()

	cases := []struct {
		name          string
		user          database.User
		query         string
		setupMocks    func(db *database.MockQuerier)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name: "Success client uses GetTicketsForUser",
			user: database.User{ID: clientID, Role: "client"},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketsForUser(gomock.Any(), database.GetTicketsForUserParams{
					UserID:   clientID,
					Limit:    25,
					Offset:   0,
					Assigned: "any",
					ViewerID: uuid.NullUUID{UUID: clientID, Valid: true},
					Sort:     "newest",
				}).Return([]database.Ticket{
					{ID: uuid.New(), Title: "Client Ticket"},
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resTickets []Ticket
				if err := json.NewDecoder(rec.Body).Decode(&resTickets); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if len(resTickets) != 1 {
					t.Errorf("Expected 1 ticket in the array, got %d", len(resTickets))
				}
				if resTickets[0].Title != "Client Ticket" {
					t.Errorf("Expected title 'Client Ticket', got '%s'", resTickets[0].Title)
				}
			},
		},
		{
			name: "Success junior uses GetTicketsForTechnician",
			user: database.User{ID: juniorID, Role: "junior"},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketsForTechnician(gomock.Any(), database.GetTicketsForTechnicianParams{
					UserID:   juniorID,
					Limit:    25,
					Offset:   0,
					Assigned: "any",
					ViewerID: uuid.NullUUID{UUID: juniorID, Valid: true},
					Sort:     "newest",
				}).Return([]database.Ticket{
					{ID: uuid.New(), Title: "Queue Ticket"},
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resTickets []Ticket
				if err := json.NewDecoder(rec.Body).Decode(&resTickets); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if len(resTickets) != 1 || resTickets[0].Title != "Queue Ticket" {
					t.Errorf("Unexpected tickets response: %+v", resTickets)
				}
			},
		},
		{
			name: "Success senior uses GetAllTickets",
			user: database.User{ID: seniorID, Role: "senior"},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAllTickets(gomock.Any(), database.GetAllTicketsParams{
					Limit:    25,
					Offset:   0,
					Assigned: "any",
					ViewerID: uuid.NullUUID{UUID: seniorID, Valid: true},
					Sort:     "newest",
				}).Return([]database.Ticket{
					{ID: uuid.New(), Title: "All Tickets"},
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resTickets []Ticket
				if err := json.NewDecoder(rec.Body).Decode(&resTickets); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if len(resTickets) != 1 || resTickets[0].Title != "All Tickets" {
					t.Errorf("Unexpected tickets response: %+v", resTickets)
				}
			},
		},
		{
			name: "DB Error",
			user: database.User{ID: clientID, Role: "client"},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketsForUser(gomock.Any(), gomock.Any()).Return(nil, errors.New("db error")).AnyTimes()
			},
			expectedCode:  http.StatusInternalServerError,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "Senior q of 3 runes searches title and description",
			user:  database.User{ID: seniorID, Role: "senior"},
			query: "q=vpn",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAllTickets(gomock.Any(), database.GetAllTicketsParams{
					Limit:             25,
					Offset:            0,
					Q:                 "vpn",
					SearchDescription: true,
					Assigned:          "any",
					ViewerID:          uuid.NullUUID{UUID: seniorID, Valid: true},
					Sort:              "newest",
				}).Return([]database.Ticket{
					{ID: uuid.New(), Title: "VPN drops"},
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var resTickets []Ticket
				if err := json.NewDecoder(rec.Body).Decode(&resTickets); err != nil {
					t.Fatalf("Could not decode response: %v", err)
				}
				if len(resTickets) != 1 || resTickets[0].Title != "VPN drops" {
					t.Errorf("Unexpected tickets response: %+v", resTickets)
				}
			},
		},
		{
			name:  "Short q searches title only",
			user:  database.User{ID: seniorID, Role: "senior"},
			query: "q=vp",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAllTickets(gomock.Any(), database.GetAllTicketsParams{
					Limit:             25,
					Offset:            0,
					Q:                 "vp",
					SearchDescription: false,
					Assigned:          "any",
					ViewerID:          uuid.NullUUID{UUID: seniorID, Valid: true},
					Sort:              "newest",
				}).Return([]database.Ticket{}, nil).Times(1)
			},
			expectedCode:  http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "Junior q still uses GetTicketsForTechnician",
			user:  database.User{ID: juniorID, Role: "junior"},
			query: "q=vpn",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketsForTechnician(gomock.Any(), database.GetTicketsForTechnicianParams{
					UserID:            juniorID,
					Limit:             25,
					Offset:            0,
					Q:                 "vpn",
					SearchDescription: true,
					Assigned:          "any",
					ViewerID:          uuid.NullUUID{UUID: juniorID, Valid: true},
					Sort:              "newest",
				}).Return([]database.Ticket{
					{ID: uuid.New(), Title: "VPN"},
				}, nil).Times(1)
			},
			expectedCode:  http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "Senior Mine uses assigned=me",
			user:  database.User{ID: seniorID, Role: "senior"},
			query: "assigned=me",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAllTickets(gomock.Any(), database.GetAllTicketsParams{
					Limit:    25,
					Offset:   0,
					Assigned: "me",
					ViewerID: uuid.NullUUID{UUID: seniorID, Valid: true},
					Sort:     "newest",
				}).Return([]database.Ticket{{ID: uuid.New(), Title: "Mine"}}, nil).Times(1)
			},
			expectedCode:  http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "Senior Inbox uses assigned=none",
			user:  database.User{ID: seniorID, Role: "senior"},
			query: "assigned=none",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAllTickets(gomock.Any(), database.GetAllTicketsParams{
					Limit:    25,
					Offset:   0,
					Assigned: "none",
					ViewerID: uuid.NullUUID{UUID: seniorID, Valid: true},
					Sort:     "newest",
				}).Return([]database.Ticket{{ID: uuid.New(), Title: "Inbox"}}, nil).Times(1)
			},
			expectedCode:  http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "Senior Paused uses suspended=1",
			user:  database.User{ID: seniorID, Role: "senior"},
			query: "suspended=1",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAllTickets(gomock.Any(), database.GetAllTicketsParams{
					Limit:     25,
					Offset:    0,
					Assigned:  "any",
					ViewerID:  uuid.NullUUID{UUID: seniorID, Valid: true},
					Sort:      "newest",
					Suspended: true,
				}).Return([]database.Ticket{{ID: uuid.New(), Title: "Paused"}}, nil).Times(1)
			},
			expectedCode:  http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "Senior Breached uses breached=1",
			user:  database.User{ID: seniorID, Role: "senior"},
			query: "breached=1",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAllTickets(gomock.Any(), database.GetAllTicketsParams{
					Limit:    25,
					Offset:   0,
					Assigned: "any",
					ViewerID: uuid.NullUUID{UUID: seniorID, Valid: true},
					Sort:     "newest",
					Breached: true,
				}).Return([]database.Ticket{{ID: uuid.New(), Title: "Late"}}, nil).Times(1)
			},
			expectedCode:  http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "Junior Inbox still uses GetTicketsForTechnician",
			user:  database.User{ID: juniorID, Role: "junior"},
			query: "assigned=none",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketsForTechnician(gomock.Any(), database.GetTicketsForTechnicianParams{
					UserID:   juniorID,
					Limit:    25,
					Offset:   0,
					Assigned: "none",
					ViewerID: uuid.NullUUID{UUID: juniorID, Valid: true},
					Sort:     "newest",
				}).Return([]database.Ticket{{ID: uuid.New(), Title: "Open"}}, nil).Times(1)
			},
			expectedCode:  http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:          "Client assigned=none is 400",
			user:          database.User{ID: clientID, Role: "client"},
			query:         "assigned=none",
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:          "Invalid assigned is 400",
			user:          database.User{ID: seniorID, Role: "senior"},
			query:         "assigned=nope",
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:          "Junior assigned=user is 403",
			user:          database.User{ID: juniorID, Role: "junior"},
			query:         "assigned=" + otherID.String(),
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusForbidden,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "Senior assigned=user uses GetAllTickets",
			user:  database.User{ID: seniorID, Role: "senior"},
			query: "assigned=" + otherID.String() + "&sort=updated",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAllTickets(gomock.Any(), database.GetAllTicketsParams{
					Limit:      25,
					Offset:     0,
					Assigned:   "user",
					AssigneeID: uuid.NullUUID{UUID: otherID, Valid: true},
					ViewerID:   uuid.NullUUID{UUID: seniorID, Valid: true},
					Sort:       "updated",
				}).Return([]database.Ticket{{ID: uuid.New(), Title: "Theirs"}}, nil).Times(1)
			},
			expectedCode:  http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:          "Junior user_id is 403",
			user:          database.User{ID: juniorID, Role: "junior"},
			query:         "user_id=" + otherID.String(),
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusForbidden,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:          "Senior user_id invalid is 400",
			user:          database.User{ID: seniorID, Role: "senior"},
			query:         "user_id=nope",
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "Senior user_id filters creator",
			user:  database.User{ID: seniorID, Role: "senior"},
			query: "user_id=" + otherID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAllTickets(gomock.Any(), database.GetAllTicketsParams{
					Limit:    25,
					Offset:   0,
					Assigned: "any",
					ViewerID: uuid.NullUUID{UUID: seniorID, Valid: true},
					OwnerID:  uuid.NullUUID{UUID: otherID, Valid: true},
					Sort:     "newest",
				}).Return([]database.Ticket{{ID: uuid.New(), Title: "Created"}}, nil).Times(1)
			},
			expectedCode:  http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "Senior sort=sla",
			user:  database.User{ID: seniorID, Role: "senior"},
			query: "sort=sla",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAllTickets(gomock.Any(), database.GetAllTicketsParams{
					Limit:    25,
					Offset:   0,
					Assigned: "any",
					ViewerID: uuid.NullUUID{UUID: seniorID, Valid: true},
					Sort:     "sla",
				}).Return([]database.Ticket{{ID: uuid.New(), Title: "Soon"}}, nil).Times(1)
			},
			expectedCode:  http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:          "Invalid sort is 400",
			user:          database.User{ID: seniorID, Role: "senior"},
			query:         "sort=nope",
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "Senior Inbox plus Critical",
			user:  database.User{ID: seniorID, Role: "senior"},
			query: "assigned=none&priority=Critical",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAllTickets(gomock.Any(), database.GetAllTicketsParams{
					Limit:    25,
					Offset:   0,
					Assigned: "none",
					ViewerID: uuid.NullUUID{UUID: seniorID, Valid: true},
					Sort:     "newest",
					Priority: "Critical",
				}).Return([]database.Ticket{{ID: uuid.New(), Title: "Inbox Critical"}}, nil).Times(1)
			},
			expectedCode:  http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "Senior category and q are AND",
			user:  database.User{ID: seniorID, Role: "senior"},
			query: "q=vpn&category=Hardware",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetAllTickets(gomock.Any(), database.GetAllTicketsParams{
					Limit:             25,
					Offset:            0,
					Q:                 "vpn",
					SearchDescription: true,
					Assigned:          "any",
					ViewerID:          uuid.NullUUID{UUID: seniorID, Valid: true},
					Sort:              "newest",
					Category:          "Hardware",
				}).Return([]database.Ticket{}, nil).Times(1)
			},
			expectedCode:  http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:          "Invalid status is 400",
			user:          database.User{ID: seniorID, Role: "senior"},
			query:         "status=nope",
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
		{
			name:  "Client status still uses GetTicketsForUser",
			user:  database.User{ID: clientID, Role: "client"},
			query: "status=Open",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketsForUser(gomock.Any(), database.GetTicketsForUserParams{
					UserID:   clientID,
					Limit:    25,
					Offset:   0,
					Assigned: "any",
					ViewerID: uuid.NullUUID{UUID: clientID, Valid: true},
					Sort:     "newest",
					Status:   "Open",
				}).Return([]database.Ticket{{ID: uuid.New(), Title: "Mine Open"}}, nil).Times(1)
			},
			expectedCode:  http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)

			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			path := "/api/tickets"
			if tc.query != "" {
				path += "?" + tc.query
			}
			req := httptest.NewRequest("GET", path, nil)
			rec := httptest.NewRecorder()

			cfg.handlerTicketsGet(rec, req, tc.user)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
			tc.checkResponse(t, rec)
		})
	}
}

func TestParseTicketSearch(t *testing.T) {
	cases := []struct {
		raw  string
		q    string
		desc bool
	}{
		{"/api/tickets", "", false},
		{"/api/tickets?q=vp", "vp", false},
		{"/api/tickets?q=vpn", "vpn", true},
		{"/api/tickets?q=%20vpn%20", "vpn", true},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.raw, nil)
		q, desc, err := parseTicketSearch(req)
		if err != nil {
			t.Fatalf("%s: unexpected error %v", tc.raw, err)
		}
		if q != tc.q || desc != tc.desc {
			t.Errorf("%s: got %q desc=%v, want %q desc=%v", tc.raw, q, desc, tc.q, tc.desc)
		}
	}
}

func TestParseTicketQueueFilter(t *testing.T) {
	cases := []struct {
		raw       string
		assigned  string
		suspended bool
		wantErr   bool
	}{
		{"/api/tickets", "any", false, false},
		{"/api/tickets?assigned=me", "me", false, false},
		{"/api/tickets?assigned=none", "none", false, false},
		{"/api/tickets?assigned=00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000001", false, false},
		{"/api/tickets?suspended=1", "any", true, false},
		{"/api/tickets?assigned=nope", "", false, true},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.raw, nil)
		assigned, suspended, err := parseTicketQueueFilter(req)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%s: expected error", tc.raw)
			}
			continue
		}
		if err != nil || assigned != tc.assigned || suspended != tc.suspended {
			t.Errorf("%s: got %q %v %v", tc.raw, assigned, suspended, err)
		}
	}
}

func TestParseTicketBreached(t *testing.T) {
	cfg := &apiConfig{}
	senior := database.User{ID: uuid.New(), Role: "senior"}

	req := httptest.NewRequest(http.MethodGet, "/api/tickets?breached=1", nil)
	query, ok := cfg.parseTicketListQuery(httptest.NewRecorder(), req, senior)
	if !ok {
		t.Fatal("expected parse ok")
	}
	if !query.Breached {
		t.Fatal("expected breached")
	}

	plain := httptest.NewRequest(http.MethodGet, "/api/tickets", nil)
	plainQuery, ok := cfg.parseTicketListQuery(httptest.NewRecorder(), plain, senior)
	if !ok {
		t.Fatal("expected parse ok")
	}
	if plainQuery.Breached {
		t.Fatal("expected breached off by default")
	}
}

func TestParseTicketSort(t *testing.T) {
	cases := []struct {
		raw     string
		sort    string
		wantErr bool
	}{
		{"/api/tickets", "newest", false},
		{"/api/tickets?sort=newest", "newest", false},
		{"/api/tickets?sort=sla", "sla", false},
		{"/api/tickets?sort=priority", "priority", false},
		{"/api/tickets?sort=updated", "updated", false},
		{"/api/tickets?sort=purge", "purge", false},
		{"/api/tickets?sort=nope", "", true},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.raw, nil)
		sort, err := parseTicketSort(req)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%s: expected error", tc.raw)
			}
			continue
		}
		if err != nil || sort != tc.sort {
			t.Errorf("%s: got %q %v", tc.raw, sort, err)
		}
	}
}

func TestParseTicketFacets(t *testing.T) {
	cases := []struct {
		raw      string
		status   string
		priority string
		category string
		wantErr  bool
	}{
		{"/api/tickets", "", "", "", false},
		{"/api/tickets?status=Open&priority=High&category=Hardware", "Open", "High", "Hardware", false},
		{"/api/tickets?status=Client+Approved", "Client Approved", "", "", false},
		{"/api/tickets?status=nope", "", "", "", true},
		{"/api/tickets?priority=nope", "", "", "", true},
		{"/api/tickets?category=nope", "", "", "", true},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.raw, nil)
		facets, err := parseTicketFacets(req)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%s: expected error", tc.raw)
			}
			continue
		}
		if err != nil || facets.Status != tc.status || facets.Priority != tc.priority || facets.Category != tc.category {
			t.Errorf("%s: got %+v %v", tc.raw, facets, err)
		}
	}
}

func TestHandlerTicketsGetByID(t *testing.T) {
	ticketID := uuid.New()
	ownerID := uuid.New()
	assigneeID := uuid.New()
	otherID := uuid.New()

	cases := []struct {
		name          string
		user          database.User
		ticketIDParam string
		setupMocks    func(db *database.MockQuerier)
		expectedCode  int
		checkResponse func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{
			name:          "Invalid UUID",
			user:          database.User{ID: ownerID, Role: "client"},
			ticketIDParam: "not-a-uuid",
			setupMocks:    func(db *database.MockQuerier) {},
			expectedCode:  http.StatusBadRequest,
		},
		{
			name:          "Not found",
			user:          database.User{ID: ownerID, Role: "client"},
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name:          "DB error",
			user:          database.User{ID: ownerID, Role: "client"},
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, errors.New("db down")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name:          "Other client gets 404 like a missing ticket",
			user:          database.User{ID: otherID, Role: "client"},
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: ownerID,
					Title:  "Secret",
				}, nil).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name:          "Owner success",
			user:          database.User{ID: ownerID, Role: "client"},
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: ownerID,
					Title:  "Mine",
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var got Ticket
				if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if got.ID != ticketID || got.Title != "Mine" || got.UserID != ownerID {
					t.Errorf("unexpected ticket DTO: %+v", got)
				}
			},
		},
		{
			name:          "Assignee success",
			user:          database.User{ID: assigneeID, Role: "junior"},
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:         ticketID,
					UserID:     ownerID,
					Title:      "Assigned",
					AssignedTo: uuid.NullUUID{UUID: assigneeID, Valid: true},
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
			checkResponse: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var got Ticket
				if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if got.Title != "Assigned" || got.AssignedTo == nil || *got.AssignedTo != assigneeID {
					t.Errorf("unexpected assigned ticket: %+v", got)
				}
			},
		},
		{
			name:          "Junior can read an unassigned inbox ticket",
			user:          database.User{ID: uuid.New(), Role: "junior"},
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: ownerID,
					Title:  "Inbox",
				}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name:          "Senior can read any ticket",
			user:          database.User{ID: uuid.New(), Role: "senior"},
			ticketIDParam: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					UserID: ownerID,
					Title:  "Any",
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

			req := httptest.NewRequest(http.MethodGet, "/api/tickets/"+tc.ticketIDParam, nil)
			req.SetPathValue("id", tc.ticketIDParam)
			rec := httptest.NewRecorder()
			cfg.handlerTicketsGetByID(rec, req, tc.user)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
			if tc.checkResponse != nil {
				tc.checkResponse(t, rec)
			}
		})
	}
}

func TestHandlerTicketsSuspend(t *testing.T) {
	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "junior"}
	// Lifecycle handlers check the caller against the loaded row, so the
	// fixture must be the caller's assigned, running ticket.
	mine := database.Ticket{ID: ticketID, Status: "Open", AssignedTo: uuid.NullUUID{UUID: testUser.ID, Valid: true}}
	foreign := database.Ticket{ID: ticketID, Status: "Open", AssignedTo: uuid.NullUUID{UUID: uuid.New(), Valid: true}}

	cases := []struct {
		name         string
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Success",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(mine, nil).Times(1)
				db.EXPECT().SuspendTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{
					ID:          ticketID,
					IsSuspended: true,
				}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name: "Not Found",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name: "Lookup DB Error",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, errors.New("db down")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name: "Not Assignee",
			setupMocks: func(db *database.MockQuerier) {
				// Rejected from the loaded row; SuspendTicket is not reached.
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(foreign, nil).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
		{
			name: "DB Error",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(mine, nil).Times(1)
				db.EXPECT().SuspendTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, errors.New("db error")).Times(1)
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
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			url := "/api/tickets/" + ticketID.String() + "/suspend"
			req := httptest.NewRequest("PUT", url, nil)
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerTicketsSuspend(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}

func TestHandlerTicketsResume(t *testing.T) {
	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "junior"}
	now := time.Now()
	suspendedTicket := database.Ticket{
		ID:          ticketID,
		Status:      "Open",
		AssignedTo:  uuid.NullUUID{UUID: testUser.ID, Valid: true},
		IsSuspended: true,
		SuspendedAt: sql.NullTime{Time: now.Add(-2 * time.Hour), Valid: true},
		SlaDeadline: sql.NullTime{Time: now.Add(2 * time.Hour), Valid: true},
	}

	cases := []struct {
		name         string
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Success",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(suspendedTicket, nil).Times(1)
				expectDefaultBusinessHours(db)
				db.EXPECT().ResumeTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{
					ID:          ticketID,
					IsSuspended: false,
				}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name: "Not Assignee",
			setupMocks: func(db *database.MockQuerier) {
				foreign := suspendedTicket
				foreign.AssignedTo = uuid.NullUUID{UUID: uuid.New(), Valid: true}
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(foreign, nil).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
		{
			name: "Changed Meanwhile",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(suspendedTicket, nil).Times(1)
				expectDefaultBusinessHours(db)
				db.EXPECT().ResumeTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusConflict,
		},
		{
			name: "DB Error",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(suspendedTicket, nil).Times(1)
				expectDefaultBusinessHours(db)
				db.EXPECT().ResumeTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, errors.New("db error")).Times(1)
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
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			url := "/api/tickets/" + ticketID.String() + "/resume"
			req := httptest.NewRequest("PUT", url, nil)
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerTicketsResume(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}

func TestHandlerUpdateSLA(t *testing.T) {
	testUser := database.User{ID: uuid.New(), Role: "senior"}

	cases := []struct {
		name         string
		reqBody      interface{}
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name:    "Success",
			reqBody: map[string]int32{"deadline_hours": 99},

			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().UpdateSLAHours(gomock.Any(), database.UpdateSLAHoursParams{
					PriorityLevel: "Critical",
					DeadlineHours: 99,
				}).Return(database.SlaSetting{
					PriorityLevel: "Critical",
					DeadlineHours: 99,
				}, nil).Times(1)
				expectDefaultBusinessHours(db)
				db.EXPECT().ListUnassignedActiveTicketsByPriority(gomock.Any(), "Critical").Return([]database.Ticket{}, nil).Times(1)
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
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), runTx: passthroughTx(testDB)}

			var bodyBytes []byte
			if str, ok := tc.reqBody.(string); ok {
				bodyBytes = []byte(str)
			} else {
				bodyBytes, _ = json.Marshal(tc.reqBody)
			}

			req := httptest.NewRequest("PUT", "/api/sla/Critical", bytes.NewReader(bodyBytes))
			req.SetPathValue("priority", "Critical")
			rec := httptest.NewRecorder()

			cfg.handlerUpdateSLA(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}

func TestHandlerTicketsUnassign(t *testing.T) {
	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "junior"}
	existing := database.Ticket{
		ID:          ticketID,
		Status:      "Open",
		AssignedTo:  uuid.NullUUID{UUID: testUser.ID, Valid: true},
		SlaDeadline: sql.NullTime{Time: time.Now().Add(4 * time.Hour), Valid: true},
	}

	cases := []struct {
		name         string
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Success",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(existing, nil).Times(1)
				db.EXPECT().UnassignTicketOwner(gomock.Any(), gomock.Any()).Return(database.Ticket{ID: ticketID}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name: "Not Assignee",
			setupMocks: func(db *database.MockQuerier) {
				foreign := existing
				foreign.AssignedTo = uuid.NullUUID{UUID: uuid.New(), Valid: true}
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(foreign, nil).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
		{
			name: "Changed Meanwhile",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(existing, nil).Times(1)
				db.EXPECT().UnassignTicketOwner(gomock.Any(), gomock.Any()).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusConflict,
		},
		{
			name: "DB Error",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(existing, nil).Times(1)
				db.EXPECT().UnassignTicketOwner(gomock.Any(), gomock.Any()).Return(database.Ticket{}, errors.New("db error")).Times(1)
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
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			req := httptest.NewRequest("PUT", "/api/tickets/"+ticketID.String()+"/unassign", nil)
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerTicketsUnassign(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}

func TestHandlerTicketsForceAssign(t *testing.T) {
	ticketID := uuid.New()
	targetID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "senior"}

	cases := []struct {
		name         string
		reqBody      interface{}
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name:    "Success",
			reqBody: map[string]interface{}{"assigned_to": targetID},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetUserById(gomock.Any(), targetID).Return(database.User{ID: targetID, Role: "junior"}, nil).AnyTimes()
				db.EXPECT().LockUserForUpdate(gomock.Any(), targetID).Return(database.User{ID: targetID, Role: "junior"}, nil).AnyTimes()
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 5}, nil).AnyTimes()
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).AnyTimes()
				// Once to check visibility and state, once inside the transaction
				// for the SLA recomputation.
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:          ticketID,
					Status:      "Open",
					SlaDeadline: sql.NullTime{Time: time.Now().Add(time.Hour), Valid: true},
				}, nil).Times(2)

				nullUUID := uuid.NullUUID{UUID: targetID, Valid: true}
				db.EXPECT().ForceAssignTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{
					ID:         ticketID,
					AssignedTo: nullUUID,
				}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name:    "Target Limit Exceeded",
			reqBody: map[string]interface{}{"assigned_to": targetID},
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{ID: ticketID, Status: "Open"}, nil).Times(1)
				db.EXPECT().GetUserById(gomock.Any(), targetID).Return(database.User{ID: targetID, Role: "junior"}, nil).Times(1)
				db.EXPECT().LockUserForUpdate(gomock.Any(), targetID).Return(database.User{ID: targetID, Role: "junior"}, nil).Times(1)
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 5}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(5), nil).Times(1)
			},
			expectedCode: http.StatusConflict, // cap exceeded is 409 on every assignment path
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), runTx: passthroughTx(testDB)}

			var bodyBytes []byte
			if str, ok := tc.reqBody.(string); ok {
				bodyBytes = []byte(str)
			} else {
				bodyBytes, _ = json.Marshal(tc.reqBody)
			}

			req := httptest.NewRequest("PUT", "/api/tickets/"+ticketID.String()+"/force_assign", bytes.NewReader(bodyBytes))
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerTicketsForceAssign(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}

func TestHandlerTicketsResolve(t *testing.T) {
	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "junior"}

	cases := []struct {
		name         string
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Success",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:          ticketID,
					Status:      "Open",
					AssignedTo:  uuid.NullUUID{UUID: testUser.ID, Valid: true},
					IsSuspended: false,
				}, nil).Times(1)
				db.EXPECT().ResolveTicket(gomock.Any(), database.ResolveTicketParams{
					ID:         ticketID,
					AssignedTo: uuid.NullUUID{UUID: testUser.ID, Valid: true},
				}).Return(database.Ticket{
					ID:     ticketID,
					Status: "Solved",
				}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name: "Suspended",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:          ticketID,
					Status:      "Open",
					AssignedTo:  uuid.NullUUID{UUID: testUser.ID, Valid: true},
					IsSuspended: true,
				}, nil).Times(1)
			},
			expectedCode: http.StatusConflict,
		},
		{
			name: "Not Assignee",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:          ticketID,
					Status:      "Open",
					AssignedTo:  uuid.NullUUID{UUID: uuid.New(), Valid: true},
					IsSuspended: false,
				}, nil).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
		{
			name: "Changed Meanwhile",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:          ticketID,
					Status:      "Open",
					AssignedTo:  uuid.NullUUID{UUID: testUser.ID, Valid: true},
					IsSuspended: false,
				}, nil).Times(1)
				db.EXPECT().ResolveTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusConflict,
		},
		{
			name: "DB Error",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:          ticketID,
					Status:      "Open",
					AssignedTo:  uuid.NullUUID{UUID: testUser.ID, Valid: true},
					IsSuspended: false,
				}, nil).Times(1)
				db.EXPECT().ResolveTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, errors.New("db error")).Times(1)
			},
			expectedCode: http.StatusInternalServerError,
		},
		{
			name: "Not Found",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name: "Lookup DB Error",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, errors.New("db down")).Times(1)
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
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			url := "/api/tickets/" + ticketID.String() + "/resolve"
			req := httptest.NewRequest("PUT", url, nil)
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerTicketsResolve(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d", tc.expectedCode, rec.Code)
			}
		})
	}
}

func TestHandlerTicketsAssign(t *testing.T) {
	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "junior"}

	cases := []struct {
		name         string
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Success",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID: ticketID,
				}, nil).Times(1)
				db.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(testUser, nil).Times(1)
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 3}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).Times(1)
				db.EXPECT().AssignTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{
					ID:         ticketID,
					AssignedTo: uuid.NullUUID{UUID: testUser.ID, Valid: true},
				}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name: "Already Assigned",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:         ticketID,
					AssignedTo: uuid.NullUUID{UUID: uuid.New(), Valid: true},
				}, nil).Times(1)
				db.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(testUser, nil).Times(1)
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 3}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).Times(1)
				db.EXPECT().AssignTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
		{
			name: "Assign Race",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID: ticketID,
				}, nil).Times(1)
				db.EXPECT().LockUserForUpdate(gomock.Any(), testUser.ID).Return(testUser, nil).Times(1)
				db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 3}, nil).Times(1)
				db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).Times(1)
				db.EXPECT().AssignTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			testDB := database.NewMockQuerier(ctrl)
			tc.setupMocks(testDB)
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), runTx: passthroughTx(testDB)}

			req := httptest.NewRequest("PUT", "/api/tickets/"+ticketID.String()+"/assign", nil)
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerTicketsAssign(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestHandlerTicketsAssignTicketMail(t *testing.T) {
	ticketID := uuid.New()
	tech := database.User{ID: uuid.New(), Role: "junior", Email: "junior@ghost.local"}
	mailer := &stubMailer{err: errors.New("smtp down")}

	ctrl := gomock.NewController(t)
	db := database.NewMockQuerier(ctrl)
	db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{ID: ticketID}, nil).Times(1)
	db.EXPECT().LockUserForUpdate(gomock.Any(), tech.ID).Return(tech, nil).Times(1)
	db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 3}, nil).Times(1)
	db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).Times(1)
	db.EXPECT().AssignTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{
		ID:         ticketID,
		AssignedTo: uuid.NullUUID{UUID: tech.ID, Valid: true},
	}, nil).Times(1)
	db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)

	cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), Mailer: mailer, runTx: passthroughTx(db)}
	req := httptest.NewRequest("PUT", "/api/tickets/"+ticketID.String()+"/assign", nil)
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()
	cfg.handlerTicketsAssign(rec, req, tech)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. Body: %s", rec.Code, rec.Body.String())
	}
	if mailer.calls != 0 {
		t.Errorf("claim mailed self: calls = %d", mailer.calls)
	}
}

func TestHandlerTicketsForceAssignTicketMail(t *testing.T) {
	ticketID := uuid.New()
	senior := database.User{ID: uuid.New(), Role: "senior"}
	target := database.User{ID: uuid.New(), Role: "junior", Email: "junior@ghost.local"}
	mailer := &stubMailer{err: errors.New("smtp down")}

	ctrl := gomock.NewController(t)
	db := database.NewMockQuerier(ctrl)
	db.EXPECT().GetUserById(gomock.Any(), target.ID).Return(target, nil).AnyTimes()
	db.EXPECT().LockUserForUpdate(gomock.Any(), target.ID).Return(target, nil).Times(1)
	db.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 5}, nil).Times(1)
	db.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil).Times(1)
	db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
		ID:          ticketID,
		Status:      "Open",
		SlaDeadline: sql.NullTime{Time: time.Now().Add(time.Hour), Valid: true},
	}, nil).Times(2)
	db.EXPECT().ForceAssignTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{
		ID:         ticketID,
		Title:      "VPN is down",
		AssignedTo: uuid.NullUUID{UUID: target.ID, Valid: true},
	}, nil).Times(1)
	db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)

	cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), Mailer: mailer, CorsOrigin: "http://localhost:8081", runTx: passthroughTx(db)}
	body, _ := json.Marshal(map[string]interface{}{"assigned_to": target.ID})
	req := httptest.NewRequest("PUT", "/api/tickets/"+ticketID.String()+"/force_assign", bytes.NewReader(body))
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()
	cfg.handlerTicketsForceAssign(rec, req, senior)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. Body: %s", rec.Code, rec.Body.String())
	}
	if mailer.calls != 1 {
		t.Errorf("mailer calls = %d, want 1", mailer.calls)
	}
	if mailer.to != target.Email {
		t.Errorf("mail to = %q", mailer.to)
	}
}

func TestHandlerTicketsClose(t *testing.T) {
	ticketID := uuid.New()
	testUser := database.User{ID: uuid.New(), Role: "senior"}

	cases := []struct {
		name         string
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name: "Success from Client Approved",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{ID: ticketID, Status: "Client Approved"}, nil).Times(1)
				db.EXPECT().CloseTicket(gomock.Any(), ticketID).Return(database.Ticket{
					ID:     ticketID,
					Status: "Closed",
				}, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusOK,
		},
		{
			name: "Wrong status",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{ID: ticketID, Status: "Solved"}, nil).Times(1)
			},
			expectedCode: http.StatusConflict,
		},
		{
			name: "Changed Meanwhile",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{ID: ticketID, Status: "Client Approved"}, nil).Times(1)
				db.EXPECT().CloseTicket(gomock.Any(), ticketID).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusConflict,
		},
		{
			name: "Not Found",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name: "DB Error",
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{ID: ticketID, Status: "Client Approved"}, nil).Times(1)
				db.EXPECT().CloseTicket(gomock.Any(), ticketID).Return(database.Ticket{}, errors.New("db error")).Times(1)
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
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			req := httptest.NewRequest("PUT", "/api/tickets/"+ticketID.String()+"/close", nil)
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()

			cfg.handlerTicketsClose(rec, req, testUser)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestHandlerTicketsDelete(t *testing.T) {
	ticketID := uuid.New()
	ownerID := uuid.New()
	owner := database.User{ID: ownerID, Role: "client"}
	senior := database.User{ID: uuid.New(), Role: "senior"}
	assignee := database.User{ID: uuid.New(), Role: "junior"}
	openTicket := database.Ticket{ID: ticketID, UserID: ownerID, Status: "Open"}

	cases := []struct {
		name         string
		user         database.User
		ticketID     string
		setupMocks   func(db *database.MockQuerier)
		expectedCode int
	}{
		{
			name:     "Owner moves own ticket to trash",
			user:     owner,
			ticketID: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(openTicket, nil).Times(1)
				db.EXPECT().SoftDeleteTicket(gomock.Any(), gomock.Any()).Return(openTicket, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusNoContent,
		},
		{
			name:     "Senior moves another user's ticket to trash",
			user:     senior,
			ticketID: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(openTicket, nil).Times(1)
				db.EXPECT().SoftDeleteTicket(gomock.Any(), gomock.Any()).Return(openTicket, nil).Times(1)
				db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).Times(1)
			},
			expectedCode: http.StatusNoContent,
		},
		{
			name:     "Assignee cannot delete",
			user:     assignee,
			ticketID: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(openTicket, nil).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
		{
			name:     "Junior assigned not owner cannot trash",
			user:     assignee,
			ticketID: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:         ticketID,
					UserID:     ownerID,
					Status:     "Open",
					AssignedTo: uuid.NullUUID{UUID: assignee.ID, Valid: true},
				}, nil).Times(1)
			},
			expectedCode: http.StatusForbidden,
		},
		{
			name:     "Already in trash",
			user:     owner,
			ticketID: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{
					ID:        ticketID,
					UserID:    ownerID,
					DeletedAt: sql.NullTime{Time: time.Now(), Valid: true},
				}, nil).Times(1)
			},
			expectedCode: http.StatusConflict,
		},
		{
			name:     "Missing ticket",
			user:     owner,
			ticketID: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(database.Ticket{}, sql.ErrNoRows).Times(1)
			},
			expectedCode: http.StatusNotFound,
		},
		{
			name:         "Invalid ID",
			user:         owner,
			ticketID:     "not-a-uuid",
			setupMocks:   func(db *database.MockQuerier) {},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:     "Soft delete fails",
			user:     owner,
			ticketID: ticketID.String(),
			setupMocks: func(db *database.MockQuerier) {
				db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(openTicket, nil).Times(1)
				db.EXPECT().SoftDeleteTicket(gomock.Any(), gomock.Any()).Return(database.Ticket{}, errors.New("db error")).Times(1)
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
			cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

			req := httptest.NewRequest(http.MethodDelete, "/api/tickets/"+tc.ticketID, nil)
			req.SetPathValue("id", tc.ticketID)
			rec := httptest.NewRecorder()

			cfg.handlerTicketsDelete(rec, req, tc.user)

			if rec.Code != tc.expectedCode {
				t.Errorf("Expected status %d, got %d. Body: %s", tc.expectedCode, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestHandlerTicketsRestore(t *testing.T) {
	ticketID := uuid.New()
	ownerID := uuid.New()
	owner := database.User{ID: ownerID, Role: "client"}
	trashed := database.Ticket{
		ID:        ticketID,
		UserID:    ownerID,
		Status:    "Open",
		DeletedAt: sql.NullTime{Time: time.Now(), Valid: true},
	}

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	testDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(trashed, nil).Times(2) // load, then re-read in the restore transaction
	testDB.EXPECT().RestoreTicket(gomock.Any(), ticketID).Return(database.Ticket{
		ID:     ticketID,
		UserID: ownerID,
		Status: "Open",
	}, nil)
	testDB.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil)

	cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), runTx: passthroughTx(testDB)}
	req := httptest.NewRequest(http.MethodPut, "/api/tickets/"+ticketID.String()+"/restore", nil)
	req.SetPathValue("id", ticketID.String())
	rec := httptest.NewRecorder()
	cfg.handlerTicketsRestore(rec, req, owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandlerTicketsPermanentDelete(t *testing.T) {
	ticketID := uuid.New()
	ownerID := uuid.New()
	owner := database.User{ID: ownerID, Role: "client"}
	openTicket := database.Ticket{ID: ticketID, UserID: ownerID, Status: "Open"}
	trashed := database.Ticket{
		ID:        ticketID,
		UserID:    ownerID,
		DeletedAt: sql.NullTime{Time: time.Now(), Valid: true},
	}

	t.Run("requires trash first", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		testDB := database.NewMockQuerier(ctrl)
		testDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(openTicket, nil)
		cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
		req := httptest.NewRequest(http.MethodDelete, "/api/tickets/"+ticketID.String()+"/permanent", nil)
		req.SetPathValue("id", ticketID.String())
		rec := httptest.NewRecorder()
		cfg.handlerTicketsPermanentDelete(rec, req, owner)
		if rec.Code != http.StatusConflict {
			t.Fatalf("expected 409, got %d", rec.Code)
		}
	})

	t.Run("owner purges trashed ticket", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		testDB := database.NewMockQuerier(ctrl)
		testDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(trashed, nil)
		testDB.EXPECT().GetAttachmentsForTicket(gomock.Any(), ticketID).Return(nil, nil)
		testDB.EXPECT().DeleteTicket(gomock.Any(), ticketID).Return(int64(1), nil)
		cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
		req := httptest.NewRequest(http.MethodDelete, "/api/tickets/"+ticketID.String()+"/permanent", nil)
		req.SetPathValue("id", ticketID.String())
		rec := httptest.NewRecorder()
		cfg.handlerTicketsPermanentDelete(rec, req, owner)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("purge deletes attachment blob", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		dir := t.TempDir()
		store := blob.NewDirStore(dir)
		key := uuid.New().String() + ".png"
		if err := store.Put(context.Background(), key, strings.NewReader("png-bytes")); err != nil {
			t.Fatalf("Put: %v", err)
		}

		testDB := database.NewMockQuerier(ctrl)
		testDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(trashed, nil)
		testDB.EXPECT().GetAttachmentsForTicket(gomock.Any(), ticketID).Return([]database.TicketAttachment{
			{ID: uuid.New(), TicketID: ticketID, FileUrl: blob.FileURL(key)},
		}, nil)
		testDB.EXPECT().DeleteTicket(gomock.Any(), ticketID).Return(int64(1), nil)

		cfg := &apiConfig{
			DB:     testDB,
			Blobs:  store,
			Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)),
		}
		req := httptest.NewRequest(http.MethodDelete, "/api/tickets/"+ticketID.String()+"/permanent", nil)
		req.SetPathValue("id", ticketID.String())
		rec := httptest.NewRecorder()
		cfg.handlerTicketsPermanentDelete(rec, req, owner)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
		}
		if _, err := os.Stat(filepath.Join(dir, key)); !os.IsNotExist(err) {
			t.Fatalf("attachment file still on disk: %v", err)
		}
	})
}

func TestHandlerTicketsTrashList(t *testing.T) {
	ownerID := uuid.New()
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	testDB.EXPECT().GetDeletedTicketsForUser(gomock.Any(), database.GetDeletedTicketsForUserParams{
		UserID:            ownerID,
		Limit:             25,
		Offset:            0,
		Q:                 "",
		SearchDescription: false,
		Assigned:          "any",
		ViewerID:          uuid.NullUUID{UUID: ownerID, Valid: true},
		Sort:              "newest",
	}).Return([]database.Ticket{{ID: uuid.New(), UserID: ownerID}}, nil)

	cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
	req := httptest.NewRequest(http.MethodGet, "/api/trash", nil)
	rec := httptest.NewRecorder()
	cfg.handlerTicketsTrashList(rec, req, database.User{ID: ownerID, Role: "client"})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandlerTicketsTrashListSearch(t *testing.T) {
	ownerID := uuid.New()
	ticketID := uuid.New()
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	testDB.EXPECT().GetDeletedTicketsForUser(gomock.Any(), database.GetDeletedTicketsForUserParams{
		UserID:            ownerID,
		Limit:             25,
		Offset:            0,
		Q:                 "vpn",
		SearchDescription: true,
		Assigned:          "any",
		ViewerID:          uuid.NullUUID{UUID: ownerID, Valid: true},
		Sort:              "newest",
	}).Return([]database.Ticket{{ID: ticketID, UserID: ownerID, Title: "VPN down"}}, nil)
	seniorID := uuid.New()
	testDB.EXPECT().GetAllDeletedTickets(gomock.Any(), database.GetAllDeletedTicketsParams{
		Limit:             25,
		Offset:            0,
		Q:                 "client@",
		SearchDescription: true,
		Assigned:          "any",
		ViewerID:          uuid.NullUUID{UUID: seniorID, Valid: true},
		Sort:              "newest",
	}).Return([]database.Ticket{{ID: ticketID, UserID: ownerID, Title: "VPN down"}}, nil)

	cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}

	clientReq := httptest.NewRequest(http.MethodGet, "/api/trash?q=vpn", nil)
	clientRec := httptest.NewRecorder()
	cfg.handlerTicketsTrashList(clientRec, clientReq, database.User{ID: ownerID, Role: "client"})
	if clientRec.Code != http.StatusOK {
		t.Fatalf("client search expected 200, got %d: %s", clientRec.Code, clientRec.Body.String())
	}

	seniorReq := httptest.NewRequest(http.MethodGet, "/api/trash?q=client%40", nil)
	seniorRec := httptest.NewRecorder()
	cfg.handlerTicketsTrashList(seniorRec, seniorReq, database.User{ID: seniorID, Role: "senior"})
	if seniorRec.Code != http.StatusOK {
		t.Fatalf("senior search expected 200, got %d: %s", seniorRec.Code, seniorRec.Body.String())
	}

	testDB.EXPECT().GetDeletedTicketsForUser(gomock.Any(), database.GetDeletedTicketsForUserParams{
		UserID:            ownerID,
		Limit:             25,
		Offset:            0,
		Q:                 "other@",
		SearchDescription: true,
		Assigned:          "any",
		ViewerID:          uuid.NullUUID{UUID: ownerID, Valid: true},
		Sort:              "newest",
	}).Return([]database.Ticket{}, nil)
	scopedReq := httptest.NewRequest(http.MethodGet, "/api/trash?q=other%40", nil)
	scopedRec := httptest.NewRecorder()
	cfg.handlerTicketsTrashList(scopedRec, scopedReq, database.User{ID: ownerID, Role: "client"})
	if scopedRec.Code != http.StatusOK {
		t.Fatalf("client scoped search expected 200, got %d: %s", scopedRec.Code, scopedRec.Body.String())
	}
}

func TestHandlerTicketsTrashListFilters(t *testing.T) {
	ownerID := uuid.New()
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testDB := database.NewMockQuerier(ctrl)
	testDB.EXPECT().GetDeletedTicketsForUser(gomock.Any(), database.GetDeletedTicketsForUserParams{
		UserID:            ownerID,
		Limit:             25,
		Offset:            0,
		Q:                 "",
		SearchDescription: false,
		Assigned:          "any",
		ViewerID:          uuid.NullUUID{UUID: ownerID, Valid: true},
		Sort:              "priority",
		Status:            "Open",
		Priority:          "High",
		Category:          "Network",
	}).Return([]database.Ticket{}, nil)
	testDB.EXPECT().GetDeletedTicketsForUser(gomock.Any(), database.GetDeletedTicketsForUserParams{
		UserID:            ownerID,
		Limit:             25,
		Offset:            0,
		Q:                 "",
		SearchDescription: false,
		Assigned:          "any",
		ViewerID:          uuid.NullUUID{UUID: ownerID, Valid: true},
		Sort:              "purge",
	}).Return([]database.Ticket{}, nil)

	cfg := &apiConfig{DB: testDB, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
	req := httptest.NewRequest(http.MethodGet, "/api/trash?sort=priority&status=Open&priority=High&category=Network", nil)
	rec := httptest.NewRecorder()
	cfg.handlerTicketsTrashList(rec, req, database.User{ID: ownerID, Role: "client"})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	purgeReq := httptest.NewRequest(http.MethodGet, "/api/trash?sort=purge", nil)
	purgeRec := httptest.NewRecorder()
	cfg.handlerTicketsTrashList(purgeRec, purgeReq, database.User{ID: ownerID, Role: "client"})
	if purgeRec.Code != http.StatusOK {
		t.Fatalf("purge sort expected 200, got %d: %s", purgeRec.Code, purgeRec.Body.String())
	}
}

func TestRouterTrashAndDeleteMethods(t *testing.T) {
	cfg := &apiConfig{
		JWTSecret: "test-secret",
		Logger:    slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}
	handler := cfg.SetupRouter()

	trashReq := httptest.NewRequest(http.MethodGet, "/api/trash", nil)
	trashRec := httptest.NewRecorder()
	handler.ServeHTTP(trashRec, trashReq)
	if trashRec.Code == http.StatusBadRequest {
		t.Fatalf("GET /api/trash must not be parsed as a ticket id: %s", trashRec.Body.String())
	}
	if trashRec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/trash expected 401, got %d: %s", trashRec.Code, trashRec.Body.String())
	}

	putReq := httptest.NewRequest(http.MethodPut, "/api/tickets/"+uuid.New().String()+"/trash", nil)
	putRec := httptest.NewRecorder()
	handler.ServeHTTP(putRec, putReq)
	if putRec.Code == http.StatusMethodNotAllowed {
		t.Fatal("PUT /api/tickets/{id}/trash is not registered")
	}
	if putRec.Code != http.StatusUnauthorized {
		t.Fatalf("PUT trash expected 401, got %d: %s", putRec.Code, putRec.Body.String())
	}
}

// TestHandlerTicketsForceAssignSuspendedAtCAS: force-assign computes the
// deadline from the ticket read on the transaction after the assignee lock
// and passes that row's suspended_at as the compare-and-set value; a miss is
// 409 "changed meanwhile".
func TestHandlerTicketsForceAssignSuspendedAtCAS(t *testing.T) {
	ticketID := uuid.New()
	target := database.User{ID: uuid.New(), Role: "junior"}
	senior := database.User{ID: uuid.New(), Role: "senior"}
	now := time.Now()
	preLock := database.Ticket{ID: ticketID, Status: ticketStatusOpen, SlaDeadline: sql.NullTime{Time: now.Add(time.Hour), Valid: true}}
	postLock := preLock
	postLock.IsSuspended = true
	// A pause of several days always spans business time, so the recomputed
	// deadline is strictly later than the stale one at any time of the week.
	postLock.SuspendedAt = sql.NullTime{Time: now.Add(-8 * 24 * time.Hour), Valid: true}

	for _, miss := range []bool{false, true} {
		t.Run(map[bool]string{false: "applies", true: "miss is 409"}[miss], func(t *testing.T) {
			ctrl := gomock.NewController(t)
			db := database.NewMockQuerier(ctrl)
			txDB := database.NewMockQuerier(ctrl)
			expectDefaultBusinessHours(db)
			db.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(preLock, nil)
			db.EXPECT().GetUserById(gomock.Any(), target.ID).Return(target, nil)
			db.EXPECT().CreateAuditLog(gomock.Any(), gomock.Any()).Return(database.AuditLog{}, nil).AnyTimes()
			db.EXPECT().GetUserById(gomock.Any(), gomock.Any()).Return(target, nil).AnyTimes()
			gomock.InOrder(
				txDB.EXPECT().LockUserForUpdate(gomock.Any(), target.ID).Return(target, nil),
				txDB.EXPECT().GetRoleLimitByRole(gomock.Any(), "junior").Return(database.RoleSetting{MaxConcurrentTickets: 5}, nil),
				txDB.EXPECT().GetActiveTicketsCount(gomock.Any(), gomock.Any()).Return(int64(0), nil),
				txDB.EXPECT().GetTicketById(gomock.Any(), ticketID).Return(postLock, nil),
				txDB.EXPECT().ForceAssignTicket(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, arg database.ForceAssignTicketParams) (database.Ticket, error) {
						if arg.ExpectedSuspendedAt != postLock.SuspendedAt {
							t.Errorf("expected_suspended_at = %v, want the post-lock read %v", arg.ExpectedSuspendedAt, postLock.SuspendedAt)
						}
						// The pre-lock row is running, so a deadline from it would be
						// preLock.SlaDeadline unchanged.
						if !arg.SlaDeadline.Valid || !arg.SlaDeadline.Time.After(preLock.SlaDeadline.Time) {
							t.Errorf("sla_deadline = %v, want extended past %v by the post-lock pause", arg.SlaDeadline, preLock.SlaDeadline.Time)
						}
						if miss {
							return database.Ticket{}, sql.ErrNoRows
						}
						return database.Ticket{ID: ticketID, AssignedTo: uuid.NullUUID{UUID: target.ID, Valid: true}}, nil
					}),
			)

			txCalls := 0
			cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), runTx: countingTx(txDB, &txCalls)}
			body, _ := json.Marshal(map[string]any{"assigned_to": target.ID})
			req := httptest.NewRequest("PUT", "/api/tickets/"+ticketID.String()+"/force_assign", bytes.NewReader(body))
			req.SetPathValue("id", ticketID.String())
			rec := httptest.NewRecorder()
			cfg.handlerTicketsForceAssign(rec, req, senior)

			want := http.StatusOK
			if miss {
				want = http.StatusConflict
			}
			if rec.Code != want {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, want, rec.Body.String())
			}
			if miss && !strings.Contains(rec.Body.String(), msgTicketChanged) {
				t.Fatalf("body = %s, want %q", rec.Body.String(), msgTicketChanged)
			}
			if txCalls != 1 {
				t.Fatalf("transaction runs = %d, want 1", txCalls)
			}
		})
	}
}
