package main

import (
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/mlclient"
)

func TestDatabaseModelsMarshalSnakeCase(t *testing.T) {
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	now := time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC)
	reason := "vacation"

	cases := []struct {
		name         string
		payload      any
		wantKeys     []string
		forbidKeys   []string
		wantContains map[string]any
	}{
		{
			name: "Category suggestion",
			payload: categorySuggestionFromML(mlclient.CategorizeResponse{
				Category:           "Network",
				CategoryConfidence: 0.72,
			}),
			wantKeys:   []string{"category", "category_confidence"},
			forbidKeys: []string{"CategoryConfidence"},
			wantContains: map[string]any{
				"category":            "Network",
				"category_confidence": 0.72,
			},
		},
		{
			name: "Comment",
			payload: databaseCommentToComment(database.TicketComment{
				ID: id, TicketID: id, UserID: id, Content: "hello", CreatedAt: now,
			}),
			wantKeys:   []string{"id", "ticket_id", "user_id", "content", "created_at"},
			forbidKeys: []string{"ID", "TicketID", "UserID"},
		},
		{
			name: "Handover with reason",
			payload: databaseHandoverToHandover(database.TicketHandover{
				ID: id, TicketID: id, FromUser: id, ToUser: id, Status: "Pending",
				Reason: sql.NullString{String: reason, Valid: true}, CreatedAt: now, UpdatedAt: now,
			}),
			wantKeys:   []string{"id", "ticket_id", "from_user", "to_user", "status", "reason"},
			forbidKeys: []string{"TicketID", "FromUser", "ToUser"},
			wantContains: map[string]any{
				"reason": reason,
			},
		},
		{
			name: "Handover without reason",
			payload: databaseHandoverToHandover(database.TicketHandover{
				ID: id, Status: "Pending",
			}),
			wantContains: map[string]any{
				"reason": nil,
			},
		},
		{
			name: "VIP",
			payload: databaseVIPRoutingToVIPRouting(database.VipRouting{
				ID: id, ClientID: id, TechnicianID: id, CreatedAt: now,
			}),
			wantKeys:   []string{"id", "client_id", "technician_id", "created_at"},
			forbidKeys: []string{"ClientID", "TechnicianID"},
		},
		{
			name: "Routing rule",
			payload: databaseRoutingRuleToRoutingRule(database.RoutingRule{
				ID: id, AssignedTo: id, Category: "Hardware",
				Subcategory: sql.NullString{String: "Printer", Valid: true}, CreatedAt: now,
			}),
			wantKeys:   []string{"id", "assigned_to", "category", "subcategory"},
			forbidKeys: []string{"AssignedTo", "Subcategory"},
		},
		{
			name: "Global setting",
			payload: databaseGlobalSettingToGlobalSetting(database.GlobalSetting{
				Key: "MAX_UPLOAD_SIZE_BYTES", Value: "5242880", UpdatedAt: now,
			}),
			wantKeys: []string{"key", "value", "updated_at"},
		},
		{
			name: "SLA setting",
			payload: databaseSLASettingToSLASetting(database.SlaSetting{
				PriorityLevel: "High", DeadlineHours: 4, UpdatedAt: now,
			}),
			wantKeys:   []string{"priority_level", "deadline_hours", "updated_at"},
			forbidKeys: []string{"PriorityLevel", "DeadlineHours"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.payload)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			var got map[string]json.RawMessage
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			for _, key := range tc.wantKeys {
				if _, ok := got[key]; !ok {
					t.Errorf("missing key %q in %s", key, raw)
				}
			}
			for _, key := range tc.forbidKeys {
				if _, ok := got[key]; ok {
					t.Errorf("unexpected PascalCase key %q in %s", key, raw)
				}
			}
			for key, want := range tc.wantContains {
				var gotVal any
				if err := json.Unmarshal(got[key], &gotVal); err != nil {
					t.Fatalf("decode %q: %v", key, err)
				}
				if gotVal != want {
					t.Errorf("key %q: want %#v, got %#v", key, want, gotVal)
				}
			}
		})
	}
}

func TestDatabaseGlobalSettingsToGlobalSettingsAllowlist(t *testing.T) {
	got := databaseGlobalSettingsToGlobalSettings([]database.GlobalSetting{
		{Key: "MAX_UPLOAD_SIZE_BYTES", Value: "1"},
		{Key: "secret_internal", Value: "nope"},
		{Key: "business_timezone", Value: "Europe/Warsaw"},
	})
	if len(got) != 2 {
		t.Fatalf("expected 2 allowlisted settings, got %d", len(got))
	}
	if got[0].Key != "MAX_UPLOAD_SIZE_BYTES" || got[1].Key != "business_timezone" {
		t.Errorf("unexpected keys: %+v", got)
	}
}

func TestEmptySliceMappersReturnJSONArray(t *testing.T) {
	raw, err := json.Marshal(databaseCommentsToComments(nil))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "[]" {
		t.Errorf("nil comments should encode as [], got %s", raw)
	}
}
