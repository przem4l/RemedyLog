package sla

import (
	"testing"
	"time"
)

func mustLoc(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	return loc
}

func warsawTime(t *testing.T, year int, month time.Month, day, hour, min int) time.Time {
	t.Helper()
	return time.Date(year, month, day, hour, min, 0, 0, mustLoc(t))
}

func TestAddBusinessDuration(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Location = mustLoc(t)

	cases := []struct {
		name     string
		from     time.Time
		hours    time.Duration
		expected time.Time
	}{
		{
			name:     "same day within window",
			from:     warsawTime(t, 2026, time.August, 10, 10, 0),
			hours:    2 * time.Hour,
			expected: warsawTime(t, 2026, time.August, 10, 12, 0),
		},
		{
			name:     "friday afternoon spills to monday",
			from:     warsawTime(t, 2026, time.August, 14, 16, 0),
			hours:    2 * time.Hour,
			expected: warsawTime(t, 2026, time.August, 17, 10, 0),
		},
		{
			name:     "start at night snaps to next business morning",
			from:     warsawTime(t, 2026, time.August, 10, 22, 0),
			hours:    1 * time.Hour,
			expected: warsawTime(t, 2026, time.August, 11, 10, 0),
		},
		{
			name:     "start on saturday snaps to monday",
			from:     warsawTime(t, 2026, time.August, 15, 12, 0),
			hours:    3 * time.Hour,
			expected: warsawTime(t, 2026, time.August, 17, 12, 0),
		},
		{
			name:     "full business day from open",
			from:     warsawTime(t, 2026, time.August, 10, 9, 0),
			hours:    8 * time.Hour,
			expected: warsawTime(t, 2026, time.August, 10, 17, 0),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := AddBusinessDuration(tc.from, tc.hours, cfg)
			if !got.Equal(tc.expected) {
				t.Fatalf("got %v, want %v", got, tc.expected)
			}
		})
	}
}

func TestExtendDeadlineAfterPauseAcrossWeekend(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Location = mustLoc(t)

	oldDeadline := warsawTime(t, 2026, time.August, 14, 16, 0)
	suspendedAt := warsawTime(t, 2026, time.August, 14, 15, 0)
	resumedAt := warsawTime(t, 2026, time.August, 17, 10, 0)

	got := ExtendDeadlineAfterPause(oldDeadline, suspendedAt, resumedAt, cfg)
	want := warsawTime(t, 2026, time.August, 17, 11, 0)
	if !got.Equal(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestBusinessDurationBetween(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Location = mustLoc(t)

	from := warsawTime(t, 2026, time.August, 14, 15, 0)
	to := warsawTime(t, 2026, time.August, 17, 10, 0)
	got := BusinessDurationBetween(from, to, cfg)
	if got != 3*time.Hour {
		t.Fatalf("got %v, want 3h", got)
	}
}

func TestParseConfigDefaults(t *testing.T) {
	cfg, err := ParseConfig("", "", "", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.StartHour != 9 || cfg.EndHour != 17 {
		t.Fatalf("unexpected hours: %d:%d-%d:%d", cfg.StartHour, cfg.StartMin, cfg.EndHour, cfg.EndMin)
	}
	if !cfg.Days[time.Monday] || cfg.Days[time.Saturday] {
		t.Fatalf("unexpected days: %#v", cfg.Days)
	}
	if cfg.Location.String() != "Europe/Warsaw" {
		t.Fatalf("unexpected location: %s", cfg.Location)
	}
}
