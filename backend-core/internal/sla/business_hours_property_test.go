package sla

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

// Property tests for the business-hours math. Inputs are random but seeded,
// so every run checks the same cases. They cluster around the 2026 DST
// transitions of Europe/Warsaw and America/New_York and around business-day
// boundaries. Asia/Kolkata (a fixed +05:30 offset, no DST) and UTC cover
// zones without transitions.

const propertyCases = 20000

var propertyZones = []string{"Europe/Warsaw", "America/New_York", "Asia/Kolkata", "UTC"}

// viewZones are the zones an input instant may be expressed in. The
// functions must give the same answer whatever zone the caller's time.Time
// carries; Pacific/Chatham adds a +12:45/+13:45 offset with DST.
var viewZones = []string{"UTC", "Europe/Warsaw", "America/New_York", "Asia/Kolkata", "Pacific/Chatham"}

// dstAnchors are 2026 DST transitions (America/New_York and Europe/Warsaw);
// random instants are drawn within a few days of them, or anywhere in 2026.
var dstAnchors = []time.Time{
	time.Date(2026, time.March, 8, 7, 0, 0, 0, time.UTC),
	time.Date(2026, time.November, 1, 6, 0, 0, 0, time.UTC),
	time.Date(2026, time.March, 29, 1, 0, 0, 0, time.UTC),
	time.Date(2026, time.October, 25, 1, 0, 0, 0, time.UTC),
}

type propGen struct {
	r *rand.Rand
}

func newPropGen(seed uint64) propGen {
	return propGen{r: rand.New(rand.NewPCG(seed, 0x5eed))}
}

func (g propGen) loc(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(propertyZones[g.r.IntN(len(propertyZones))])
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	return loc
}

// config returns the default window or a random one: any start and end
// minute with end after start (as ParseConfig allows), any non-empty set of
// weekdays.
func (g propGen) config(t *testing.T) Config {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Location = g.loc(t)
	if g.r.IntN(3) == 0 {
		return cfg
	}
	start := g.r.IntN(24*60 - 1)
	end := start + 1 + g.r.IntN(24*60-1-start)
	cfg.StartHour, cfg.StartMin = start/60, start%60
	cfg.EndHour, cfg.EndMin = end/60, end%60
	cfg.Days = map[time.Weekday]bool{}
	for len(cfg.Days) == 0 {
		for d := time.Sunday; d <= time.Saturday; d++ {
			if g.r.IntN(2) == 0 {
				cfg.Days[d] = true
			}
		}
	}
	return cfg
}

// instant returns a time near a DST transition or anywhere in 2026; a third
// of them are moved onto a boundary of their local day. A quarter are moved
// off the minute grid (by up to a minute, down to the nanosecond), and half
// are expressed in a zone other than cfg.Location.
func (g propGen) instant(t *testing.T, cfg Config) time.Time {
	t.Helper()
	at := g.alignedInstant(cfg)
	if g.r.IntN(4) == 0 {
		at = at.Add(time.Duration(g.r.Int64N(int64(2*time.Minute))) - time.Minute)
	}
	if g.r.IntN(2) == 0 {
		loc, err := time.LoadLocation(viewZones[g.r.IntN(len(viewZones))])
		if err != nil {
			t.Fatalf("load location: %v", err)
		}
		at = at.In(loc)
	}
	return at
}

// alignedInstant returns a minute-aligned time in cfg.Location.
func (g propGen) alignedInstant(cfg Config) time.Time {
	var base time.Time
	if g.r.IntN(4) == 0 {
		base = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(g.r.IntN(365*24*60)) * time.Minute)
	} else {
		anchor := dstAnchors[g.r.IntN(len(dstAnchors))]
		base = anchor.Add(time.Duration(g.r.IntN(2*9*24*60)-9*24*60) * time.Minute)
	}
	base = base.In(cfg.Location)
	if g.r.IntN(3) != 0 {
		return base
	}
	y, m, d := base.Date()
	nudge := time.Duration(g.r.IntN(3)-1) * time.Minute
	switch g.r.IntN(3) {
	case 0:
		return time.Date(y, m, d, cfg.StartHour, cfg.StartMin, 0, 0, cfg.Location).Add(nudge)
	case 1:
		return time.Date(y, m, d, cfg.EndHour, cfg.EndMin, 0, 0, cfg.Location).Add(nudge)
	default:
		return time.Date(y, m, d, 0, 0, 0, 0, cfg.Location).Add(nudge)
	}
}

// span returns a non-negative duration up to ten days, minute-aligned.
func (g propGen) span() time.Duration {
	return time.Duration(g.r.IntN(10*24*60+1)) * time.Minute
}

// oracleBusinessDuration is an independent reference for
// BusinessDurationBetween: it walks calendar dates with time.Date (never by
// adding 24h) and sums each business day's window clipped to [from, to].
func oracleBusinessDuration(from, to time.Time, cfg Config) time.Duration {
	if !to.After(from) {
		return 0
	}
	y, m, d := from.In(cfg.Location).Date()
	var total time.Duration
	for i := -1; ; i++ {
		noon := time.Date(y, m, d+i, 12, 0, 0, 0, cfg.Location)
		ny, nm, nd := noon.Date()
		open := time.Date(ny, nm, nd, cfg.StartHour, cfg.StartMin, 0, 0, cfg.Location)
		if open.After(to) && noon.After(to) {
			return total
		}
		if !cfg.Days[noon.Weekday()] {
			continue
		}
		closeAt := time.Date(ny, nm, nd, cfg.EndHour, cfg.EndMin, 0, 0, cfg.Location)
		lo, hi := open, closeAt
		if from.After(lo) {
			lo = from
		}
		if to.Before(hi) {
			hi = to
		}
		if hi.After(lo) {
			total += hi.Sub(lo)
		}
	}
}

func describeCfg(cfg Config) string {
	days := ""
	for d := time.Sunday; d <= time.Saturday; d++ {
		if cfg.Days[d] {
			days += d.String()[:3] + ","
		}
	}
	return fmt.Sprintf("%02d:%02d-%02d:%02d [%s] %s", cfg.StartHour, cfg.StartMin, cfg.EndHour, cfg.EndMin, days, cfg.Location)
}

// propertyFailures stops a property after a few counterexamples so a broken
// invariant does not print thousands of lines.
type propertyFailures struct {
	t *testing.T
	n int
}

func (f *propertyFailures) fail(format string, args ...any) bool {
	f.t.Helper()
	f.n++
	f.t.Errorf(format, args...)
	return f.n >= 5
}

func TestPropertyBusinessDurationBetween(t *testing.T) {
	g := newPropGen(1)
	f := &propertyFailures{t: t}
	for i := 0; i < propertyCases; i++ {
		cfg := g.config(t)
		a := g.instant(t, cfg)
		var b time.Time
		if g.r.IntN(2) == 0 {
			b = g.instant(t, cfg)
		} else {
			b = a.Add(g.span())
		}
		got := BusinessDurationBetween(a, b, cfg)
		want := oracleBusinessDuration(a, b, cfg)
		wall := b.Sub(a)
		switch {
		case got < 0:
			if f.fail("negative: BusinessDurationBetween(%v, %v) = %v; cfg %s", a, b, got, describeCfg(cfg)) {
				return
			}
		case !b.After(a) && got != 0:
			if f.fail("to <= from but BusinessDurationBetween(%v, %v) = %v; cfg %s", a, b, got, describeCfg(cfg)) {
				return
			}
		case b.After(a) && got > wall:
			if f.fail("more than wall clock: BusinessDurationBetween(%v, %v) = %v > %v; cfg %s", a, b, got, wall, describeCfg(cfg)) {
				return
			}
		case got != want:
			if f.fail("BusinessDurationBetween(%v, %v) = %v, oracle %v; cfg %s", a, b, got, want, describeCfg(cfg)) {
				return
			}
		}
	}
}

func TestPropertyBusinessDurationAdditive(t *testing.T) {
	g := newPropGen(2)
	f := &propertyFailures{t: t}
	for i := 0; i < propertyCases; i++ {
		cfg := g.config(t)
		a := g.instant(t, cfg)
		m := a.Add(g.span())
		b := m.Add(g.span())
		whole := BusinessDurationBetween(a, b, cfg)
		parts := BusinessDurationBetween(a, m, cfg) + BusinessDurationBetween(m, b, cfg)
		if whole != parts {
			if f.fail("not additive at %v: [%v, %v] = %v, parts sum %v; cfg %s", m, a, b, whole, parts, describeCfg(cfg)) {
				return
			}
		}
	}
}

// TestPropertyBusinessDurationZeroOutsideWindow: from a day's close to the
// next business day's open there is no business time, including over a
// weekend and across a DST change.
func TestPropertyBusinessDurationZeroOutsideWindow(t *testing.T) {
	g := newPropGen(3)
	f := &propertyFailures{t: t}
	for i := 0; i < propertyCases; i++ {
		cfg := g.config(t)
		y, m, d := g.instant(t, cfg).In(cfg.Location).Date()
		closeAt := time.Date(y, m, d, cfg.EndHour, cfg.EndMin, 0, 0, cfg.Location)
		var nextOpen time.Time
		for k := 1; k <= 7; k++ {
			noon := time.Date(y, m, d+k, 12, 0, 0, 0, cfg.Location)
			if cfg.Days[noon.Weekday()] {
				ny, nm, nd := noon.Date()
				nextOpen = time.Date(ny, nm, nd, cfg.StartHour, cfg.StartMin, 0, 0, cfg.Location)
				break
			}
		}
		if !nextOpen.After(closeAt) {
			continue
		}
		gap := nextOpen.Sub(closeAt)
		a := closeAt.Add(time.Duration(g.r.Int64N(int64(gap))))
		b := a.Add(time.Duration(g.r.Int64N(int64(nextOpen.Sub(a)) + 1)))
		if got := BusinessDurationBetween(a, b, cfg); got != 0 {
			if f.fail("closed window [%v, %v] has business time %v; cfg %s", a, b, got, describeCfg(cfg)) {
				return
			}
		}
	}
}

func TestPropertyAddBusinessDuration(t *testing.T) {
	g := newPropGen(4)
	f := &propertyFailures{t: t}
	for i := 0; i < propertyCases; i++ {
		cfg := g.config(t)
		from := g.instant(t, cfg)
		d := time.Duration(g.r.IntN(120*60+1)) * time.Minute
		if g.r.IntN(4) == 0 {
			d += time.Duration(g.r.Int64N(int64(time.Minute)))
		}
		got := AddBusinessDuration(from, d, cfg)
		if got.Before(from) {
			if f.fail("AddBusinessDuration(%v, %v) = %v, before from; cfg %s", from, d, got, describeCfg(cfg)) {
				return
			}
			continue
		}
		if back := BusinessDurationBetween(from, got, cfg); back != d {
			if f.fail("AddBusinessDuration(%v, %v) = %v, but BusinessDurationBetween back = %v; cfg %s", from, d, got, back, describeCfg(cfg)) {
				return
			}
			continue
		}
		// The independent oracle agrees that exactly d elapses.
		if want := oracleBusinessDuration(from, got, cfg); want != d {
			if f.fail("AddBusinessDuration(%v, %v) = %v, but the oracle counts %v; cfg %s", from, d, got, want, describeCfg(cfg)) {
				return
			}
			continue
		}
		// Earliest such instant: a nanosecond earlier the duration is not
		// reached, by the implementation or by the oracle.
		if d > 0 {
			early := got.Add(-time.Nanosecond)
			if BusinessDurationBetween(from, early, cfg) >= d || oracleBusinessDuration(from, early, cfg) >= d {
				if f.fail("AddBusinessDuration(%v, %v) = %v is not the earliest instant; cfg %s", from, d, got, describeCfg(cfg)) {
					return
				}
			}
		}
	}
}

func TestPropertyExtendDeadlineAfterPause(t *testing.T) {
	g := newPropGen(5)
	f := &propertyFailures{t: t}
	for i := 0; i < propertyCases; i++ {
		cfg := g.config(t)
		suspendedAt := g.instant(t, cfg)
		var oldDeadline time.Time
		if g.r.IntN(5) == 0 {
			oldDeadline = suspendedAt.Add(-g.span())
		} else {
			oldDeadline = suspendedAt.Add(g.span())
		}
		resumedAt := suspendedAt.Add(g.span())
		got := ExtendDeadlineAfterPause(oldDeadline, suspendedAt, resumedAt, cfg)
		if got.Before(oldDeadline) {
			if f.fail("pause made the deadline earlier: old %v, suspended %v, resumed %v -> %v; cfg %s",
				oldDeadline, suspendedAt, resumedAt, got, describeCfg(cfg)) {
				return
			}
			continue
		}
		if !oldDeadline.After(suspendedAt) {
			if !got.Equal(oldDeadline) {
				if f.fail("deadline already passed at suspend moved: old %v, suspended %v, resumed %v -> %v; cfg %s",
					oldDeadline, suspendedAt, resumedAt, got, describeCfg(cfg)) {
					return
				}
			}
			continue
		}
		left := BusinessDurationBetween(suspendedAt, oldDeadline, cfg)
		after := BusinessDurationBetween(resumedAt, got, cfg)
		if left != after {
			if f.fail("remaining business time not preserved: old %v, suspended %v, resumed %v -> %v; left %v, after %v; cfg %s",
				oldDeadline, suspendedAt, resumedAt, got, left, after, describeCfg(cfg)) {
				return
			}
		}
	}
}

// TestExtendDeadlineAfterPauseNeverShortens: a pause that starts after the
// day's close, with the deadline before the next open, leaves no business
// time to carry over. The deadline must stay where it was, not move back to
// the resume instant.
func TestExtendDeadlineAfterPauseNeverShortens(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Location = mustLoc(t)

	cases := []struct {
		name                            string
		oldDeadline, suspended, resumed time.Time
		want                            time.Time
	}{
		{
			name:        "pause and resume after close, deadline at midnight",
			oldDeadline: warsawTime(t, 2026, time.August, 15, 0, 0),
			suspended:   warsawTime(t, 2026, time.August, 14, 20, 0),
			resumed:     warsawTime(t, 2026, time.August, 14, 21, 0),
			want:        warsawTime(t, 2026, time.August, 15, 0, 0),
		},
		{
			name:        "instant pause at the end of the remaining time",
			oldDeadline: warsawTime(t, 2026, time.August, 14, 20, 0),
			suspended:   warsawTime(t, 2026, time.August, 14, 16, 0),
			resumed:     warsawTime(t, 2026, time.August, 14, 16, 0),
			want:        warsawTime(t, 2026, time.August, 14, 20, 0),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtendDeadlineAfterPause(tc.oldDeadline, tc.suspended, tc.resumed, cfg)
			if !got.Equal(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// TestBusinessHoursAroundDSTDayLength: the next business day is the next
// calendar date, not 24h later. On a 25-hour day (DST ends) an opening hour
// before 01:00 plus 24h is still the same date, which used to loop forever;
// on a 23-hour day (DST starts) an opening hour after 23:00 plus 24h skipped
// a date.
func TestBusinessHoursAroundDSTDayLength(t *testing.T) {
	loc := mustLoc(t)
	everyDay := map[time.Weekday]bool{}
	for d := time.Sunday; d <= time.Saturday; d++ {
		everyDay[d] = true
	}
	at := func(month time.Month, day, hour, min int) time.Time {
		return time.Date(2026, month, day, hour, min, 0, 0, loc)
	}

	// withWatchdog fails instead of hanging the whole test binary.
	withWatchdog := func(t *testing.T, fn func()) {
		t.Helper()
		done := make(chan struct{})
		go func() {
			defer close(done)
			fn()
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("did not return: business-day walk does not advance")
		}
	}

	t.Run("25-hour day, opening before 01:00", func(t *testing.T) {
		cfg := Config{StartHour: 0, StartMin: 30, EndHour: 8, EndMin: 0, Days: everyDay, Location: loc}
		// Sunday 2026-10-25 has 25 hours in Europe/Warsaw.
		var between time.Duration
		var added time.Time
		withWatchdog(t, func() {
			between = BusinessDurationBetween(at(time.October, 25, 9, 0), at(time.October, 26, 9, 0), cfg)
			added = AddBusinessDuration(at(time.October, 25, 9, 0), time.Hour, cfg)
		})
		if between != 7*time.Hour+30*time.Minute {
			t.Errorf("BusinessDurationBetween = %v, want 7h30m (Monday 00:30-08:00)", between)
		}
		if want := at(time.October, 26, 1, 30); !added.Equal(want) {
			t.Errorf("AddBusinessDuration = %v, want %v", added, want)
		}
	})

	t.Run("23-hour day, opening after 23:00", func(t *testing.T) {
		cfg := Config{StartHour: 23, StartMin: 30, EndHour: 23, EndMin: 45, Days: everyDay, Location: loc}
		// Sunday 2026-03-29 has 23 hours in Europe/Warsaw.
		got := BusinessDurationBetween(at(time.March, 28, 23, 50), at(time.March, 30, 0, 0), cfg)
		if got != 15*time.Minute {
			t.Errorf("BusinessDurationBetween = %v, want 15m (Sunday 23:30-23:45)", got)
		}
		added := AddBusinessDuration(at(time.March, 28, 23, 50), 5*time.Minute, cfg)
		if want := at(time.March, 29, 23, 35); !added.Equal(want) {
			t.Errorf("AddBusinessDuration = %v, want %v", added, want)
		}
	})
}
