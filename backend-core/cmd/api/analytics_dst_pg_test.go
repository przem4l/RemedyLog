package main

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/sla"
)

// TestAnalyticsTrendDSTPG runs the trend through the router on real
// Postgres, in business zones whose DST changes skip or repeat an hour or
// a midnight. Every ticket in the range must be counted exactly once in
// both the created and the resolved series.
func TestAnalyticsTrendDSTPG(t *testing.T) {
	e := newPGEnv(t)
	senior := e.user("senior")
	client := e.user("client")

	for _, tc := range []struct {
		name, zone, rng string
		at              []string // created_at = updated_at of each ticket
		buckets         int      // 0 = not checked
	}{
		{name: "Warsaw spring-forward day", zone: "Europe/Warsaw", rng: "2026-03-29",
			at: []string{"2026-03-29T01:30:00Z"}, buckets: 23},
		{name: "New York fall-back day", zone: "America/New_York", rng: "2026-11-01",
			at: []string{"2026-11-01T05:30:00Z", "2026-11-01T06:30:00Z"}, buckets: 24},
		{name: "Cairo skipped midnight", zone: "Africa/Cairo", rng: "2026-04-24",
			at: []string{"2026-04-23T22:30:00Z", "2026-04-23T23:30:00Z"}, buckets: 23},
		{name: "Lord Howe half-hour spring-forward", zone: "Australia/Lord_Howe", rng: "2026-10-04",
			at: []string{"2026-10-03T15:45:00Z", "2026-10-03T16:10:00Z"}, buckets: 24},
		{name: "Azores repeated midnight, daily", zone: "Atlantic/Azores", rng: "2026-10-24:2026-10-26",
			at: []string{"2026-10-25T12:00:00Z"}, buckets: 3},
		{name: "Havana repeated midnight, monthly", zone: "America/Havana", rng: "2037-09-01:2037-12-31",
			at: []string{"2037-11-15T12:00:00Z"}, buckets: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := time.LoadLocation(tc.zone); err != nil {
				t.Skipf("host tzdata lacks %s: %v", tc.zone, err)
			}
			setAnalyticsZone(t, e, senior, tc.zone)
			tech := e.user("junior")
			for _, at := range tc.at {
				tk := e.ticket(ticketSpec{owner: client.ID, assignee: tech.ID, status: ticketStatusSolved})
				if _, err := e.db.Exec(`UPDATE tickets SET created_at = $2, updated_at = $2 WHERE id = $1`, tk.ID, mustUTC(t, at)); err != nil {
					t.Fatalf("backdate: %v", err)
				}
			}
			code, body := e.do(http.MethodGet, "/api/analytics/technician/"+tech.ID.String()+"?range="+tc.rng, senior, nil)
			if code != http.StatusOK {
				t.Fatalf("range %s = %d, want 200; body %s", tc.rng, code, body)
			}
			var out struct {
				Created  []TrendPoint `json:"created"`
				Resolved []TrendPoint `json:"resolved"`
			}
			if err := json.Unmarshal(body, &out); err != nil {
				t.Fatalf("decode: %v", err)
			}
			for name, series := range map[string][]TrendPoint{"created": out.Created, "resolved": out.Resolved} {
				var total int64
				seen := map[string]bool{}
				for _, p := range series {
					total += p.Count
					if seen[p.T] {
						t.Fatalf("%s: duplicate bucket %s; points %+v", name, p.T, series)
					}
					seen[p.T] = true
				}
				if total != int64(len(tc.at)) {
					t.Fatalf("%s total = %d, want %d; points %+v", name, total, len(tc.at), series)
				}
				if tc.buckets != 0 && len(series) != tc.buckets {
					t.Fatalf("%s has %d buckets, want %d; points %+v", name, len(series), tc.buckets, series)
				}
			}
		})
	}

	t.Run("Havana ten-year range ending on a skipped midnight", func(t *testing.T) {
		if _, err := time.LoadLocation("America/Havana"); err != nil {
			t.Skipf("host tzdata lacks America/Havana: %v", err)
		}
		setAnalyticsZone(t, e, senior, "America/Havana")
		code, body := e.do(http.MethodGet, "/api/analytics/overview?range=2026-03-09:2036-03-09", senior, nil)
		if code != http.StatusOK {
			t.Fatalf("overview = %d, want 200; body %s", code, body)
		}
	})
}

// setAnalyticsZone stores zone as business_timezone through the API.
func setAnalyticsZone(t *testing.T, e *pgEnv, senior database.User, zone string) {
	t.Helper()
	code, body := e.do(http.MethodPut, "/api/settings/"+sla.SettingTimezone, senior, map[string]any{"value": zone})
	if code != http.StatusOK {
		t.Fatalf("PUT business_timezone %s = %d; body %s", zone, code, body)
	}
}
