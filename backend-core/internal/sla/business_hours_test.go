package sla

import (
	"strings"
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

func TestParseConfigErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		start    string
		end      string
		days     string
		timezone string
		wantSub  string
	}{
		{name: "invalid clock format", start: "9am", end: "", days: "", timezone: "", wantSub: SettingStart},
		{name: "invalid hour", start: "25:00", end: "", days: "", timezone: "", wantSub: SettingStart},
		{name: "invalid minute", start: "09:60", end: "", days: "", timezone: "", wantSub: SettingStart},
		{name: "invalid end clock", start: "", end: "nope", days: "", timezone: "", wantSub: SettingEnd},
		{name: "end before start", start: "17:00", end: "09:00", days: "", timezone: "", wantSub: SettingEnd},
		{name: "end equals start", start: "09:00", end: "09:00", days: "", timezone: "", wantSub: SettingEnd},
		{name: "invalid weekday token", start: "", end: "", days: "1,foo,5", timezone: "", wantSub: SettingDays},
		{name: "weekday out of range", start: "", end: "", days: "0", timezone: "", wantSub: SettingDays},
		{name: "empty weekday set", start: "", end: "", days: ",,", timezone: "", wantSub: SettingDays},
		{name: "invalid timezone", start: "", end: "", days: "", timezone: "Not/AZone", wantSub: SettingTimezone},
		{name: "Local is not a zone name", start: "", end: "", days: "", timezone: "Local", wantSub: SettingTimezone},
		{name: "local in lower case", start: "", end: "", days: "", timezone: "local", wantSub: SettingTimezone},
		{name: "doubled slash", start: "", end: "", days: "", timezone: "Europe//Warsaw", wantSub: SettingTimezone},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseConfig(tc.start, tc.end, tc.days, tc.timezone)
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("error %q should mention %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestParseConfigExplicitValues(t *testing.T) {
	t.Parallel()

	cfg, err := ParseConfig("08:30", "16:15", "1,7", "UTC")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.StartHour != 8 || cfg.StartMin != 30 || cfg.EndHour != 16 || cfg.EndMin != 15 {
		t.Fatalf("unexpected hours: %d:%d-%d:%d", cfg.StartHour, cfg.StartMin, cfg.EndHour, cfg.EndMin)
	}
	if !cfg.Days[time.Monday] || !cfg.Days[time.Sunday] || cfg.Days[time.Tuesday] {
		t.Fatalf("unexpected days: %#v", cfg.Days)
	}
	if cfg.Location.String() != "UTC" {
		t.Fatalf("unexpected location: %s", cfg.Location)
	}
}

func TestAddBusinessDurationZeroOrNegative(t *testing.T) {
	t.Parallel()

	cfg := DefaultConfig()
	cfg.Location = mustLoc(t)
	from := warsawTime(t, 2026, time.August, 10, 10, 0)

	if got := AddBusinessDuration(from, 0, cfg); !got.Equal(from) {
		t.Fatalf("zero duration: got %v, want %v", got, from)
	}
	if got := AddBusinessDuration(from, -time.Hour, cfg); !got.Equal(from) {
		t.Fatalf("negative duration: got %v, want %v", got, from)
	}
}

// TestAddBusinessDurationZeroConfig: a zero Config falls back to
// DefaultConfig for every duration, including zero and negative ones (which
// used to call time.Time.In(nil) and panic).
func TestAddBusinessDurationZeroConfig(t *testing.T) {
	t.Parallel()

	from := time.Date(2026, time.August, 10, 8, 0, 0, 0, time.UTC)
	for _, d := range []time.Duration{0, -time.Hour, time.Hour} {
		got := AddBusinessDuration(from, d, Config{})
		want := AddBusinessDuration(from, d, DefaultConfig())
		if !got.Equal(want) || got.Location().String() != want.Location().String() {
			t.Errorf("AddBusinessDuration(%v, %v, Config{}) = %v, want %v", from, d, got, want)
		}
	}
}

func TestLoadTimezone(t *testing.T) {
	t.Parallel()

	// On Linux, time.LoadLocation accepts "", "Local", "localtime",
	// "posixrules", "Europe//Warsaw", and "Europe/./Warsaw"; the rest are
	// rejected by Go already, or exist only where the host tzdata has
	// posix/ and right/ trees, and are listed defensively. Postgres
	// AT TIME ZONE rejects all of them except localtime and posixrules
	// (postgres:15.18 lists both), which resolve per host tzdata and so may
	// name different zones on the API and database hosts.
	rejected := []string{
		"",
		"Local",
		"LOCAL",
		"localtime",
		"Localtime",
		"posixrules",
		"Europe//Warsaw",
		"Europe/./Warsaw",
		"Europe/../Europe/Warsaw",
		"/Europe/Warsaw",
		"Europe/Warsaw/",
		"Europe\\Warsaw",
		"posix/Europe/Warsaw",
		"right/Europe/Warsaw",
		"Posix/Europe/Warsaw",
	}
	for _, name := range rejected {
		t.Run("rejects "+name, func(t *testing.T) {
			t.Parallel()
			if loc, err := LoadTimezone(name); err == nil {
				t.Fatalf("LoadTimezone(%q) = %v, want an error", name, loc)
			}
		})
	}

	accepted := []string{"UTC", "Etc/GMT+1", "America/Argentina/Buenos_Aires", "Europe/Warsaw"}
	for _, name := range accepted {
		t.Run("accepts "+name, func(t *testing.T) {
			t.Parallel()
			loc, err := LoadTimezone(name)
			if err != nil {
				t.Fatalf("LoadTimezone(%q): %v", name, err)
			}
			if loc.String() != name {
				t.Fatalf("LoadTimezone(%q).String() = %q", name, loc.String())
			}
		})
	}
}
