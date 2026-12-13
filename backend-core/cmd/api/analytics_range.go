package main

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

const defaultAnalyticsRange = "14d"

var errInvalidAnalyticsRange = errors.New("range must be 1d, 7d, 14d, 30d, 1y, all, a day (YYYY-MM-DD), or a period (YYYY-MM-DD:YYYY-MM-DD)")

type analyticsRange struct {
	ID     string
	Trunc  string
	Start  time.Time
	End    time.Time
	NowLoc *time.Location
}

type TrendPoint struct {
	T     string `json:"t"`
	Count int64  `json:"count"`
}

type trendCount struct {
	Bucket time.Time
	Count  int64
}

func parseAnalyticsRange(raw string, now time.Time, loc *time.Location, oldest sql.NullTime) (analyticsRange, error) {
	if loc == nil {
		loc = time.UTC
	}
	id := strings.TrimSpace(raw)
	if id == "" {
		id = defaultAnalyticsRange
	}
	now = now.In(loc)
	today := truncateIn(now, loc, "day")
	switch id {
	case "1d":
		return analyticsRange{ID: id, Trunc: "hour", Start: today, End: addDays(today, 1), NowLoc: loc}, nil
	case "7d":
		return analyticsRange{ID: id, Trunc: "day", Start: addDays(today, -6), End: addDays(today, 1), NowLoc: loc}, nil
	case "14d":
		return analyticsRange{ID: id, Trunc: "day", Start: addDays(today, -13), End: addDays(today, 1), NowLoc: loc}, nil
	case "30d":
		return analyticsRange{ID: id, Trunc: "day", Start: addDays(today, -29), End: addDays(today, 1), NowLoc: loc}, nil
	case "1y":
		month := truncateIn(now, loc, "month")
		return analyticsRange{ID: id, Trunc: "month", Start: addMonths(month, -11), End: addMonths(month, 1), NowLoc: loc}, nil
	case "all":
		month := truncateIn(now, loc, "month")
		start := month
		if oldest.Valid {
			start = truncateIn(oldest.Time, loc, "month")
		}
		return analyticsRange{ID: id, Trunc: "month", Start: start, End: addMonths(month, 1), NowLoc: loc}, nil
	default:
		return parseCalendarAnalyticsRange(id, loc)
	}
}

func parseCalendarAnalyticsRange(id string, loc *time.Location) (analyticsRange, error) {
	fromRaw, toRaw, ok := splitCalendarRange(id)
	if !ok {
		return analyticsRange{}, errInvalidAnalyticsRange
	}
	start, err := parseCalendarDay(fromRaw, loc)
	if err != nil {
		return analyticsRange{}, errInvalidAnalyticsRange
	}
	endDay, err := parseCalendarDay(toRaw, loc)
	if err != nil {
		return analyticsRange{}, errInvalidAnalyticsRange
	}
	// Compare calendar dates, not local instants: ten years after a day
	// can start an hour later (or earlier) when one of the two midnights
	// is skipped by DST, and the handlers pre-check the range in UTC.
	fromDate, toDate := dateUTC(start), dateUTC(endDay)
	if toDate.Before(fromDate) || toDate.After(fromDate.AddDate(10, 0, 0)) {
		return analyticsRange{}, errInvalidAnalyticsRange
	}
	end := addDays(endDay, 1)
	// Count calendar days, not elapsed hours: a day with a DST change is
	// 23 or 25 hours long.
	days := int(toDate.Sub(fromDate).Hours()/24) + 1
	trunc := "day"
	switch {
	case days == 1:
		trunc = "hour"
	case days > 62:
		trunc = "month"
		start = truncateIn(start, loc, "month")
		end = addMonths(truncateIn(endDay, loc, "month"), 1)
	}
	return analyticsRange{ID: id, Trunc: trunc, Start: start, End: end, NowLoc: loc}, nil
}

func splitCalendarRange(id string) (from string, to string, ok bool) {
	if _, err := parseCalendarDay(id, time.UTC); err == nil && len(id) == 10 {
		return id, id, true
	}
	from, to, found := strings.Cut(id, ":")
	if !found || from == "" || to == "" {
		return "", "", false
	}
	return from, to, true
}

// parseCalendarDay returns the first instant of the calendar day raw in loc.
// The date is validated in UTC, where every day starts at midnight, so a
// day whose local midnight is skipped by DST is still accepted.
func parseCalendarDay(raw string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	t, err := time.Parse("2006-01-02", raw)
	if err != nil || t.Format("2006-01-02") != raw {
		return time.Time{}, errInvalidAnalyticsRange
	}
	return startOfDay(t.Year(), t.Month(), t.Day(), loc), nil
}

// startOfDay is the first instant of the local calendar day (y, m, d) in
// loc; out-of-range values are normalized as in time.Date. Where a DST
// change skips local midnight (America/Havana, America/Santiago),
// time.Date resolves 00:00 to 23:00 of the previous day; the day then
// starts at the transition instead. Postgres resolves the missing local
// time the same way for date_trunc(...) AT TIME ZONE, so buckets match.
func startOfDay(y int, m time.Month, d int, loc *time.Location) time.Time {
	t := time.Date(y, m, d, 0, 0, 0, 0, loc)
	want := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	if t.Day() != want.Day() || t.Month() != want.Month() || t.Year() != want.Year() {
		if _, end := t.ZoneBounds(); !end.IsZero() {
			return end
		}
	}
	return t
}

// dateUTC is UTC midnight of t's local calendar date, for day arithmetic
// that DST cannot skew.
func dateUTC(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// addDays is the first instant of the local day n days after t's.
func addDays(t time.Time, n int) time.Time {
	return startOfDay(t.Year(), t.Month(), t.Day()+n, t.Location())
}

// addMonths is the first instant of the first day of the month n months
// after t's.
func addMonths(t time.Time, n int) time.Time {
	return startOfDay(t.Year(), t.Month()+time.Month(n), 1, t.Location())
}

func truncateIn(t time.Time, loc *time.Location, unit string) time.Time {
	t = t.In(loc)
	switch unit {
	case "hour":
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, loc)
	case "week":
		weekday := int(t.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		return startOfDay(t.Year(), t.Month(), t.Day()+1-weekday, loc)
	case "month":
		return startOfDay(t.Year(), t.Month(), 1, loc)
	default:
		return startOfDay(t.Year(), t.Month(), t.Day(), loc)
	}
}

// bucketsFor lists the trend buckets of r: one per local hour, day, week
// (from Monday, as Postgres date_trunc('week')) or month in r.NowLoc.
func bucketsFor(r analyticsRange) []time.Time {
	if r.NowLoc == nil {
		r.NowLoc = time.UTC
	}
	out := make([]time.Time, 0, 64)
	switch r.Trunc {
	case "hour":
		day := r.Start.In(r.NowLoc)
		for h := 0; h < 24; h++ {
			b := time.Date(day.Year(), day.Month(), day.Day(), h, 0, 0, 0, r.NowLoc)
			// time.Date moves an hour skipped by DST onto a neighbouring
			// hour; that hour has its own bucket, so drop this one. A
			// skip shorter than an hour (Australia/Lord_Howe 02:00-02:30)
			// keeps the hour at its first real instant (02:30), which is
			// also where Postgres puts it.
			local := b.In(r.NowLoc)
			if local.Hour() != h || local.Day() != day.Day() || b.Before(r.Start) || !b.Before(r.End) {
				continue
			}
			out = append(out, b)
		}
	case "week":
		for t := truncateIn(r.Start, r.NowLoc, "week"); t.Before(r.End); t = addDays(t, 7) {
			out = append(out, t)
		}
	case "month":
		for t := r.Start; t.Before(r.End); t = addMonths(t, 1) {
			out = append(out, t)
		}
	default:
		for t := r.Start; t.Before(r.End); t = addDays(t, 1) {
			out = append(out, t)
		}
	}
	return out
}

// fillTrend lays the Postgres counts on buckets, with zero where a bucket
// has no row. Rows and buckets are joined by local wall-clock time in the
// buckets' zone, not by instant: where a local time repeats (DST
// fall-back), Postgres resolves date_trunc(...) AT TIME ZONE to the later
// offset and time.Date to the earlier one, so the same bucket can be two
// instants an hour apart.
func fillTrend(buckets []time.Time, rows []trendCount) []TrendPoint {
	loc := time.UTC
	if len(buckets) > 0 {
		loc = buckets[0].Location()
	}
	counts := make(map[string]int64, len(rows))
	for _, row := range rows {
		counts[trendKey(row.Bucket, loc)] += row.Count
	}
	out := make([]TrendPoint, 0, len(buckets))
	for _, bucket := range buckets {
		out = append(out, TrendPoint{
			T:     bucket.Format(time.RFC3339),
			Count: counts[trendKey(bucket, loc)],
		})
	}
	return out
}

// trendKey is the local wall-clock label of a bucket start.
func trendKey(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("2006-01-02T15:04")
}
