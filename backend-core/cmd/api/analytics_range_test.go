package main

import (
	"database/sql"
	"testing"
	"time"
)

func warsawNow(t *testing.T) (time.Time, *time.Location) {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		t.Fatalf("load Warsaw: %v", err)
	}
	return time.Date(2026, 9, 20, 15, 4, 0, 0, loc), loc
}

func TestParseAnalyticsRange(t *testing.T) {
	now, loc := warsawNow(t)
	today := time.Date(2026, 9, 20, 0, 0, 0, 0, loc)

	t.Run("empty and 14d are fourteen days including today", func(t *testing.T) {
		got, err := parseAnalyticsRange("", now, loc, sql.NullTime{})
		if err != nil || got.ID != "14d" || got.Trunc != "day" {
			t.Fatalf("empty: %+v %v", got, err)
		}
		if !got.Start.Equal(today.AddDate(0, 0, -13)) || !got.End.Equal(today.AddDate(0, 0, 1)) {
			t.Fatalf("14d window %v %v", got.Start, got.End)
		}
		if n := len(bucketsFor(got)); n != 14 {
			t.Fatalf("14d buckets: %d", n)
		}
		named, err := parseAnalyticsRange("14d", now, loc, sql.NullTime{})
		if err != nil || !named.Start.Equal(got.Start) {
			t.Fatalf("14d: %+v %v", named, err)
		}
	})

	t.Run("7d is seven calendar days with zeros fillable", func(t *testing.T) {
		got, err := parseAnalyticsRange("7d", now, loc, sql.NullTime{})
		if err != nil {
			t.Fatal(err)
		}
		buckets := bucketsFor(got)
		if len(buckets) != 7 {
			t.Fatalf("got %d buckets", len(buckets))
		}
		if !buckets[0].Equal(today.AddDate(0, 0, -6)) || !buckets[6].Equal(today) {
			t.Fatalf("order %v .. %v", buckets[0], buckets[6])
		}
	})

	t.Run("1d is twenty-four hours", func(t *testing.T) {
		got, err := parseAnalyticsRange("1d", now, loc, sql.NullTime{})
		if err != nil {
			t.Fatal(err)
		}
		buckets := bucketsFor(got)
		if got.Trunc != "hour" || len(buckets) != 24 {
			t.Fatalf("1d: trunc=%s n=%d", got.Trunc, len(buckets))
		}
		if buckets[0].Hour() != 0 || buckets[23].Hour() != 23 {
			t.Fatalf("hours %v %v", buckets[0], buckets[23])
		}
	})

	t.Run("1y uses twelve months and all uses months from oldest", func(t *testing.T) {
		year, err := parseAnalyticsRange("1y", now, loc, sql.NullTime{})
		if err != nil || year.Trunc != "month" {
			t.Fatalf("1y: %+v %v", year, err)
		}
		months := bucketsFor(year)
		if len(months) != 12 {
			t.Fatalf("1y months %d", len(months))
		}
		wantStart := time.Date(2025, 10, 1, 0, 0, 0, 0, loc)
		wantLast := time.Date(2026, 9, 1, 0, 0, 0, 0, loc)
		if !months[0].Equal(wantStart) || !months[11].Equal(wantLast) {
			t.Fatalf("1y window %v .. %v", months[0], months[11])
		}
		oldest := sql.NullTime{Valid: true, Time: time.Date(2026, 7, 2, 12, 0, 0, 0, loc)}
		all, err := parseAnalyticsRange("all", now, loc, oldest)
		if err != nil || all.Trunc != "month" {
			t.Fatalf("all: %+v %v", all, err)
		}
		allMonths := bucketsFor(all)
		if len(allMonths) != 3 {
			t.Fatalf("Jul-Sep: %d %v", len(allMonths), allMonths)
		}
	})

	t.Run("rejects unknown range", func(t *testing.T) {
		_, err := parseAnalyticsRange("nope", now, loc, sql.NullTime{})
		if err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("calendar day is twenty-four hours", func(t *testing.T) {
		got, err := parseAnalyticsRange("2026-09-17", now, loc, sql.NullTime{})
		if err != nil {
			t.Fatal(err)
		}
		buckets := bucketsFor(got)
		want := time.Date(2026, 9, 17, 0, 0, 0, 0, loc)
		if got.Trunc != "hour" || len(buckets) != 24 || !got.Start.Equal(want) || !got.End.Equal(want.AddDate(0, 0, 1)) {
			t.Fatalf("day: %+v n=%d", got, len(buckets))
		}
	})

	t.Run("calendar period uses inclusive days", func(t *testing.T) {
		got, err := parseAnalyticsRange("2026-09-01:2026-09-07", now, loc, sql.NullTime{})
		if err != nil {
			t.Fatal(err)
		}
		buckets := bucketsFor(got)
		if got.Trunc != "day" || len(buckets) != 7 {
			t.Fatalf("period: trunc=%s n=%d", got.Trunc, len(buckets))
		}
		if !buckets[0].Equal(time.Date(2026, 9, 1, 0, 0, 0, 0, loc)) || !buckets[6].Equal(time.Date(2026, 9, 7, 0, 0, 0, 0, loc)) {
			t.Fatalf("period window %v .. %v", buckets[0], buckets[6])
		}
	})

	t.Run("same-day period is hourly", func(t *testing.T) {
		got, err := parseAnalyticsRange("2026-09-17:2026-09-17", now, loc, sql.NullTime{})
		if err != nil || got.Trunc != "hour" {
			t.Fatalf("%+v %v", got, err)
		}
	})

	t.Run("long period uses months", func(t *testing.T) {
		got, err := parseAnalyticsRange("2026-01-15:2026-09-20", now, loc, sql.NullTime{})
		if err != nil || got.Trunc != "month" {
			t.Fatalf("%+v %v", got, err)
		}
		months := bucketsFor(got)
		if len(months) != 9 {
			t.Fatalf("Jan-Sep: %d", len(months))
		}
	})

	t.Run("rejects inverted or impossible calendar", func(t *testing.T) {
		if _, err := parseAnalyticsRange("2026-09-20:2026-09-01", now, loc, sql.NullTime{}); err == nil {
			t.Fatal("inverted")
		}
		if _, err := parseAnalyticsRange("2026-09-31", now, loc, sql.NullTime{}); err == nil {
			t.Fatal("sep 31")
		}
	})
}

func TestFillTrendInsertsZeros(t *testing.T) {
	_, loc := warsawNow(t)
	day := time.Date(2026, 9, 18, 0, 0, 0, 0, loc)
	buckets := []time.Time{day, day.AddDate(0, 0, 1), day.AddDate(0, 0, 2)}
	points := fillTrend(buckets, []trendCount{{Bucket: day.AddDate(0, 0, 1), Count: 3}})
	if len(points) != 3 || points[0].Count != 0 || points[1].Count != 3 || points[2].Count != 0 {
		t.Fatalf("%+v", points)
	}
	if points[0].T == "" || points[1].T == points[0].T {
		t.Fatalf("timestamps %+v", points)
	}
}

// TestParseAnalyticsRangeSkippedMidnight covers zones whose DST change skips
// local midnight (Cuba, Chile). time.Date resolves the missing 00:00 to
// 23:00 of the previous day; a day must start at its first real instant,
// which is also where Postgres puts date_trunc('day', ...) AT TIME ZONE.
func TestParseAnalyticsRangeSkippedMidnight(t *testing.T) {
	load := func(t *testing.T, name string) *time.Location {
		t.Helper()
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Skipf("host tzdata lacks %s: %v", name, err)
		}
		return loc
	}
	utc := func(s string) time.Time {
		t.Helper()
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatalf("parse %s: %v", s, err)
		}
		return v
	}

	for _, tc := range []struct {
		zone, day string
		start     time.Time // first instant of day (01:00 after the jump)
		nextDay   time.Time // midnight of the following day
	}{
		{"America/Havana", "2026-03-08", utc("2026-03-08T05:00:00Z"), utc("2026-03-09T04:00:00Z")},
		{"America/Santiago", "2026-09-06", utc("2026-09-06T04:00:00Z"), utc("2026-09-07T03:00:00Z")},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			loc := load(t, tc.zone)
			now := time.Date(2026, 10, 1, 12, 0, 0, 0, loc)

			got, err := parseAnalyticsRange(tc.day, now, loc, sql.NullTime{})
			if err != nil {
				t.Fatalf("parseAnalyticsRange(%q) error = %v, want nil", tc.day, err)
			}
			if !got.Start.Equal(tc.start) || !got.End.Equal(tc.nextDay) || got.Trunc != "hour" {
				t.Fatalf("day window %v .. %v (%s), want %v .. %v (hour)", got.Start, got.End, got.Trunc, tc.start, tc.nextDay)
			}
			if hours := bucketsFor(got); len(hours) != 23 || !hours[0].Equal(tc.start) {
				t.Fatalf("hourly buckets %v, want 23 starting at %v", hours, tc.start)
			}

			// A period that ends the day before the jump ends at its first
			// instant, not one hour into the previous day.
			before := time.Date(tc.start.Year(), tc.start.Month(), tc.start.Day()-1, 12, 0, 0, 0, loc).Format("2006-01-02")
			got, err = parseAnalyticsRange(before, now, loc, sql.NullTime{})
			if err != nil || !got.End.Equal(tc.start) {
				t.Fatalf("%s window end %v (err %v), want %v", before, got.End, err, tc.start)
			}

			// Daily buckets across the jump land on each local day's first
			// instant.
			from := time.Date(tc.start.Year(), tc.start.Month(), tc.start.Day()-3, 12, 0, 0, 0, loc).Format("2006-01-02")
			to := time.Date(tc.start.Year(), tc.start.Month(), tc.start.Day()+3, 12, 0, 0, 0, loc).Format("2006-01-02")
			got, err = parseAnalyticsRange(from+":"+to, now, loc, sql.NullTime{})
			if err != nil || got.Trunc != "day" {
				t.Fatalf("period %s:%s = %+v, %v", from, to, got, err)
			}
			buckets := bucketsFor(got)
			if len(buckets) != 7 || !buckets[3].Equal(tc.start) || !buckets[4].Equal(tc.nextDay) {
				t.Fatalf("buckets %v, want 7 with [3]=%v [4]=%v", buckets, tc.start, tc.nextDay)
			}
			for i, b := range buckets {
				if b.In(loc).Hour() > 1 || (i != 3 && b.In(loc).Hour() != 0) {
					t.Fatalf("bucket %d = %v, want local midnight", i, b.In(loc))
				}
			}

			// A preset window whose today is the jump day.
			jumpNow := tc.start.Add(10 * time.Hour)
			got, err = parseAnalyticsRange("7d", jumpNow, loc, sql.NullTime{})
			if err != nil || !got.End.Equal(tc.nextDay) {
				t.Fatalf("7d on the jump day end %v (err %v), want %v", got.End, err, tc.nextDay)
			}
			if s := got.Start.In(loc); s.Hour() != 0 || s.Minute() != 0 {
				t.Fatalf("7d on the jump day start %v, want local midnight", s)
			}
		})
	}
}

// TestParseAnalyticsRangeCountsCalendarDays pins that a period's length is
// counted in calendar days: two days across the spring DST change are 47
// hours long but still two daily buckets, not one hourly day.
func TestParseAnalyticsRangeCountsCalendarDays(t *testing.T) {
	now, loc := warsawNow(t)
	for _, period := range []string{"2026-03-28:2026-03-29", "2026-10-24:2026-10-25"} {
		got, err := parseAnalyticsRange(period, now, loc, sql.NullTime{})
		if err != nil || got.Trunc != "day" {
			t.Fatalf("%s = %+v, %v; want daily", period, got, err)
		}
		if n := len(bucketsFor(got)); n != 2 {
			t.Fatalf("%s buckets: %d, want 2", period, n)
		}
	}
}

func loadZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Skipf("host tzdata lacks %s: %v", name, err)
	}
	return loc
}

func mustUTC(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("parse %s: %v", s, err)
	}
	return v
}

// TestBucketsForHourlyDST: an hourly day has one bucket per local hour that
// exists. A skipped hour must not produce a second bucket on the instant of
// its neighbour (which double-counts that hour's tickets), and a repeated
// hour is one bucket.
func TestBucketsForHourlyDST(t *testing.T) {
	for _, tc := range []struct {
		zone, day string
		skipped   []int // local hours that do not exist that day
		first     string
		extra     map[int]string // bucket index -> instant, for odd offsets
	}{
		{zone: "Europe/Warsaw", day: "2026-03-29", skipped: []int{2}, first: "2026-03-28T23:00:00Z"},
		{zone: "America/New_York", day: "2026-03-08", skipped: []int{2}, first: "2026-03-08T05:00:00Z"},
		{zone: "Africa/Cairo", day: "2026-04-24", skipped: []int{0}, first: "2026-04-23T22:00:00Z"},
		{zone: "America/New_York", day: "2026-11-01", first: "2026-11-01T04:00:00Z"},
		{zone: "Europe/Warsaw", day: "2026-10-25", first: "2026-10-24T22:00:00Z"},
		// Lord Howe skips 02:00-02:30 only; Postgres buckets that half
		// hour at 02:30+11, so the bucket stays.
		{zone: "Australia/Lord_Howe", day: "2026-10-04", first: "2026-10-03T13:30:00Z",
			extra: map[int]string{2: "2026-10-03T15:30:00Z", 3: "2026-10-03T16:00:00Z"}},
	} {
		t.Run(tc.zone+" "+tc.day, func(t *testing.T) {
			loc := loadZone(t, tc.zone)
			r, err := parseAnalyticsRange(tc.day, time.Date(2026, 12, 1, 12, 0, 0, 0, loc), loc, sql.NullTime{})
			if err != nil || r.Trunc != "hour" {
				t.Fatalf("parse %s: %+v %v", tc.day, r, err)
			}
			buckets := bucketsFor(r)
			if want := 24 - len(tc.skipped); len(buckets) != want {
				t.Fatalf("got %d buckets, want %d: %v", len(buckets), want, buckets)
			}
			if !buckets[0].Equal(mustUTC(t, tc.first)) {
				t.Fatalf("first bucket %v, want %s", buckets[0].UTC(), tc.first)
			}
			skipped := map[int]bool{}
			for _, h := range tc.skipped {
				skipped[h] = true
			}
			wantHour := 0
			for i, b := range buckets {
				for skipped[wantHour] {
					wantHour++
				}
				local := b.In(loc)
				if local.Format("2006-01-02") != tc.day || local.Hour() != wantHour {
					t.Fatalf("bucket %d = %v, want hour %d of %s", i, local, wantHour, tc.day)
				}
				if i > 0 && !b.After(buckets[i-1]) {
					t.Fatalf("bucket %d = %v not after %v", i, b, buckets[i-1])
				}
				wantHour++
			}
			for i, s := range tc.extra {
				if !buckets[i].Equal(mustUTC(t, s)) {
					t.Fatalf("bucket %d = %v, want %s", i, buckets[i].UTC(), s)
				}
			}
		})
	}
}

// TestFillTrendMatchesPostgresBuckets feeds fillTrend the bucket instants
// Postgres 15 returns for date_trunc(unit, ts AT TIME ZONE tz) AT TIME ZONE
// tz (checked on postgres:15.18). Where a local time repeats, Postgres
// picks the later (standard) offset and Go the earlier one; the counts must
// still land in the right bucket.
func TestFillTrendMatchesPostgresBuckets(t *testing.T) {
	for _, tc := range []struct {
		name, zone, rng string
		pgBucket        string
		wantLocal       string // local label of the bucket that gets the count
	}{
		{"hour repeated by fall-back", "America/New_York", "2026-11-01", "2026-11-01T06:00:00Z", "2026-11-01T01"},
		{"day starting in a repeated midnight", "Atlantic/Azores", "2026-10-24:2026-10-26", "2026-10-25T01:00:00Z", "2026-10-25T00"},
		{"month starting in a repeated midnight", "America/Havana", "2037-09-01:2037-12-31", "2037-11-01T05:00:00Z", "2037-11-01T00"},
		{"day starting at a skipped midnight", "America/Havana", "2026-03-05:2026-03-11", "2026-03-08T05:00:00Z", "2026-03-08T01"},
		{"half hour after a skipped 02:00", "Australia/Lord_Howe", "2026-10-04", "2026-10-03T15:30:00Z", "2026-10-04T02"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loc := loadZone(t, tc.zone)
			r, err := parseAnalyticsRange(tc.rng, time.Date(2026, 12, 1, 12, 0, 0, 0, loc), loc, sql.NullTime{})
			if err != nil {
				t.Fatalf("parse %s: %v", tc.rng, err)
			}
			points := fillTrend(bucketsFor(r), []trendCount{{Bucket: mustUTC(t, tc.pgBucket), Count: 2}})
			var total int64
			got := ""
			for _, p := range points {
				total += p.Count
				if p.Count > 0 {
					pt, err := time.Parse(time.RFC3339, p.T)
					if err != nil {
						t.Fatalf("point T %q: %v", p.T, err)
					}
					got = pt.In(loc).Format("2006-01-02T15")
				}
			}
			if total != 2 || got != tc.wantLocal {
				t.Fatalf("total %d in %q, want 2 in %q; points %+v", total, got, tc.wantLocal, points)
			}
		})
	}
}

// TestBucketsForWeekStartsOnMonday: Postgres date_trunc('week') starts weeks
// on Monday, so week buckets must too, whatever day the range starts on.
func TestBucketsForWeekStartsOnMonday(t *testing.T) {
	loc := loadZone(t, "Europe/Warsaw")
	r := analyticsRange{Trunc: "week", Start: startOfDay(2026, 3, 12, loc), End: startOfDay(2026, 4, 2, loc), NowLoc: loc}
	buckets := bucketsFor(r)
	want := []time.Time{startOfDay(2026, 3, 9, loc), startOfDay(2026, 3, 16, loc), startOfDay(2026, 3, 23, loc), startOfDay(2026, 3, 30, loc)}
	if len(buckets) != len(want) {
		t.Fatalf("weeks %v, want %v", buckets, want)
	}
	for i := range want {
		if !buckets[i].Equal(want[i]) {
			t.Fatalf("week %d = %v, want %v", i, buckets[i], want[i])
		}
	}
	// Postgres puts the week of 2026-03-12 at 2026-03-08T23:00:00Z.
	points := fillTrend(buckets, []trendCount{{Bucket: mustUTC(t, "2026-03-08T23:00:00Z"), Count: 1}})
	if points[0].Count != 1 {
		t.Fatalf("week points %+v", points)
	}
}

// TestParseAnalyticsRangeAgreesAcrossZones: the handlers validate the range
// in UTC (400) and parse it again in the business zone; a range valid in
// UTC must not fail there (500). Ten years after a day with a skipped
// midnight is the edge.
func TestParseAnalyticsRangeAgreesAcrossZones(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for _, zone := range []string{"America/Havana", "America/Santiago", "Europe/Warsaw", "Africa/Cairo", "Atlantic/Azores"} {
		loc := loadZone(t, zone)
		for d := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC); d.Year() == 2026; d = d.AddDate(0, 0, 1) {
			for _, end := range []time.Time{d.AddDate(10, 0, -1), d.AddDate(10, 0, 0), d.AddDate(10, 0, 1)} {
				rng := d.Format("2006-01-02") + ":" + end.Format("2006-01-02")
				_, errUTC := parseAnalyticsRange(rng, now, time.UTC, sql.NullTime{})
				_, errLoc := parseAnalyticsRange(rng, now, loc, sql.NullTime{})
				if (errUTC == nil) != (errLoc == nil) {
					t.Fatalf("%s %s: UTC err %v, local err %v", zone, rng, errUTC, errLoc)
				}
			}
		}
	}
	if _, err := parseAnalyticsRange("2026-03-09:2036-03-09", now, loadZone(t, "America/Havana"), sql.NullTime{}); err != nil {
		t.Fatalf("Havana ten years: %v", err)
	}
	if _, err := parseAnalyticsRange("2026-03-09:2036-03-10", now, time.UTC, sql.NullTime{}); err == nil {
		t.Fatal("ten years and a day accepted")
	}
}

func TestAnalyticsRangeIDTrims(t *testing.T) {
	for raw, want := range map[string]string{"": "14d", " all ": "all", "\tall\n": "all", "   ": "14d", "1y": "1y"} {
		if got := analyticsRangeID(raw); got != want {
			t.Fatalf("analyticsRangeID(%q) = %q, want %q", raw, got, want)
		}
	}
}
