// Package sla provides Service Level Agreement helpers, including business-hours math.
package sla

import (
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"
)

const (
	SettingStart    = "business_hours_start"
	SettingEnd      = "business_hours_end"
	SettingDays     = "business_days"
	SettingTimezone = "business_timezone"

	DefaultStart    = "09:00"
	DefaultEnd      = "17:00"
	DefaultDays     = "1,2,3,4,5"
	DefaultTimezone = "Europe/Warsaw"
)

// Config describes a weekly business-hours window used for SLA deadlines.
type Config struct {
	StartHour int
	StartMin  int
	EndHour   int
	EndMin    int
	Days      map[time.Weekday]bool
	Location  *time.Location
}

// DefaultConfig returns Mon–Fri 09:00–17:00 in Europe/Warsaw.
func DefaultConfig() Config {
	loc, err := time.LoadLocation(DefaultTimezone)
	if err != nil {
		loc = time.FixedZone("Europe/Warsaw", 2*60*60)
	}
	return Config{
		StartHour: 9,
		StartMin:  0,
		EndHour:   17,
		EndMin:    0,
		Days: map[time.Weekday]bool{
			time.Monday:    true,
			time.Tuesday:   true,
			time.Wednesday: true,
			time.Thursday:  true,
			time.Friday:    true,
		},
		Location: loc,
	}
}

// ParseConfig builds a Config from global_settings values.
// Empty strings fall back to defaults (09:00–17:00, Mon–Fri, Europe/Warsaw).
func ParseConfig(start, end, days, timezone string) (Config, error) {
	cfg := DefaultConfig()

	if start == "" {
		start = DefaultStart
	}
	if end == "" {
		end = DefaultEnd
	}
	if days == "" {
		days = DefaultDays
	}
	if timezone == "" {
		timezone = DefaultTimezone
	}

	sh, sm, err := parseClock(start)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", SettingStart, err)
	}
	eh, em, err := parseClock(end)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", SettingEnd, err)
	}
	if eh*60+em <= sh*60+sm {
		return Config{}, fmt.Errorf("%s must be after %s", SettingEnd, SettingStart)
	}

	daySet, err := parseDays(days)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", SettingDays, err)
	}
	if len(daySet) == 0 {
		return Config{}, fmt.Errorf("%s must include at least one weekday", SettingDays)
	}

	loc, err := LoadTimezone(timezone)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", SettingTimezone, err)
	}

	cfg.StartHour, cfg.StartMin = sh, sm
	cfg.EndHour, cfg.EndMin = eh, em
	cfg.Days = daySet
	cfg.Location = loc
	return cfg, nil
}

// LoadTimezone loads an IANA zone name such as "Europe/Warsaw" or "UTC".
// The analytics queries pass the same name to Postgres AT TIME ZONE, so it
// refuses names that time.LoadLocation accepts but that Postgres rejects or
// may resolve to another zone:
//   - "" and "Local" (any letter case): the API server's own zone;
//   - "localtime" and "posixrules" (any letter case): host tzdata aliases,
//     which the API and database hosts may point at different zones;
//   - "posix/..." and "right/..." (any letter case): tzdata subtrees that
//     Postgres does not know;
//   - non-canonical paths: a leading or trailing "/", "//", any "." or "\\",
//     which Postgres does not know.
func LoadTimezone(name string) (*time.Location, error) {
	if !isCanonicalZoneName(name) {
		return nil, fmt.Errorf("invalid time zone %q, use an IANA name such as %s", name, DefaultTimezone)
	}
	return time.LoadLocation(name)
}

func isCanonicalZoneName(name string) bool {
	if name == "" || path.Clean(name) != name ||
		strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") ||
		strings.ContainsAny(name, ".\\") {
		return false
	}
	lower := strings.ToLower(name)
	switch lower {
	case "local", "localtime", "posixrules":
		return false
	}
	return !strings.HasPrefix(lower, "posix/") && !strings.HasPrefix(lower, "right/")
}

func parseClock(value string) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid time %q, expected HH:MM", value)
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 23 {
		return 0, 0, fmt.Errorf("invalid hour in %q", value)
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("invalid minute in %q", value)
	}
	return h, m, nil
}

func parseDays(value string) (map[time.Weekday]bool, error) {
	out := make(map[time.Weekday]bool)
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 1 || n > 7 {
			return nil, fmt.Errorf("invalid weekday %q (use 1=Mon .. 7=Sun)", part)
		}
		var wd time.Weekday
		if n == 7 {
			wd = time.Sunday
		} else {
			wd = time.Weekday(n)
		}
		out[wd] = true
	}
	return out, nil
}

func (c Config) dayStart(t time.Time) time.Time {
	y, m, d := t.In(c.Location).Date()
	return time.Date(y, m, d, c.StartHour, c.StartMin, 0, 0, c.Location)
}

func (c Config) dayEnd(t time.Time) time.Time {
	y, m, d := t.In(c.Location).Date()
	return time.Date(y, m, d, c.EndHour, c.EndMin, 0, 0, c.Location)
}

func (c Config) isBusinessDay(t time.Time) bool {
	return c.Days[t.In(c.Location).Weekday()]
}

// nextBusinessDayStart returns the opening time of the first business day
// after t's local date. It steps by calendar date, not by 24h: a DST day has
// 23 or 25 hours, so adding 24h to an opening near midnight can land on the
// same date (which never advances) or skip a date.
func (c Config) nextBusinessDayStart(t time.Time) time.Time {
	y, m, d := t.In(c.Location).Date()
	for i := 1; i <= 7; i++ {
		// Weekday of the calendar date, independent of the zone's offsets.
		if c.Days[time.Date(y, m, d+i, 0, 0, 0, 0, time.UTC).Weekday()] {
			return time.Date(y, m, d+i, c.StartHour, c.StartMin, 0, 0, c.Location)
		}
	}
	// No business days configured (ParseConfig refuses that): one date on.
	return time.Date(y, m, d+1, c.StartHour, c.StartMin, 0, 0, c.Location)
}

func (c Config) snapForward(t time.Time) time.Time {
	t = t.In(c.Location)
	for i := 0; i < 14; i++ {
		if !c.isBusinessDay(t) {
			t = c.nextBusinessDayStart(t)
			continue
		}
		start, end := c.dayStart(t), c.dayEnd(t)
		if t.Before(start) {
			return start
		}
		if !t.Before(end) {
			t = c.nextBusinessDayStart(t)
			continue
		}
		return t
	}
	return t
}

// AddBusinessDuration advances from by d, counting only business-window time.
func AddBusinessDuration(from time.Time, d time.Duration, cfg Config) time.Time {
	if cfg.Location == nil {
		cfg = DefaultConfig()
	}
	if d <= 0 {
		return from.In(cfg.Location)
	}

	remaining := d
	t := cfg.snapForward(from)

	for remaining > 0 {
		end := cfg.dayEnd(t)
		available := end.Sub(t)
		if available <= 0 {
			t = cfg.nextBusinessDayStart(t)
			continue
		}
		if remaining <= available {
			return t.Add(remaining)
		}
		remaining -= available
		t = cfg.nextBusinessDayStart(t)
	}
	return t
}

// BusinessDurationBetween returns how much business time elapses from -> to.
// Returns 0 if to is before from.
func BusinessDurationBetween(from, to time.Time, cfg Config) time.Duration {
	if cfg.Location == nil {
		cfg = DefaultConfig()
	}
	from = from.In(cfg.Location)
	to = to.In(cfg.Location)
	if !to.After(from) {
		return 0
	}

	var total time.Duration
	t := cfg.snapForward(from)
	if t.After(to) {
		return 0
	}

	for t.Before(to) {
		end := cfg.dayEnd(t)
		segmentEnd := end
		if to.Before(end) {
			segmentEnd = to
		}
		if segmentEnd.After(t) {
			total += segmentEnd.Sub(t)
		}
		if !to.After(end) {
			break
		}
		t = cfg.nextBusinessDayStart(t)
	}
	return total
}

// ExtendDeadlineAfterPause recomputes sla_deadline after a suspend window,
// preserving the remaining business-time that was left at suspendedAt.
//
// A pause never moves the deadline earlier. AddBusinessDuration returns the
// earliest instant at which the remaining business time is used up, which
// can be before the old deadline when that deadline lies outside business
// hours (no business time left at all, or the remainder ends at a close the
// old deadline was past). The old deadline is kept then; the business time
// between the two instants is zero, so the remainder is still preserved.
func ExtendDeadlineAfterPause(oldDeadline, suspendedAt, resumedAt time.Time, cfg Config) time.Time {
	if !oldDeadline.After(suspendedAt) {
		return oldDeadline
	}
	remaining := BusinessDurationBetween(suspendedAt, oldDeadline, cfg)
	extended := AddBusinessDuration(resumedAt, remaining, cfg)
	if extended.Before(oldDeadline) {
		return oldDeadline
	}
	return extended
}
