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
		return analyticsRange{ID: id, Trunc: "hour", Start: today, End: today.AddDate(0, 0, 1), NowLoc: loc}, nil
	case "7d":
		return analyticsRange{ID: id, Trunc: "day", Start: today.AddDate(0, 0, -6), End: today.AddDate(0, 0, 1), NowLoc: loc}, nil
	case "14d":
		return analyticsRange{ID: id, Trunc: "day", Start: today.AddDate(0, 0, -13), End: today.AddDate(0, 0, 1), NowLoc: loc}, nil
	case "30d":
		return analyticsRange{ID: id, Trunc: "day", Start: today.AddDate(0, 0, -29), End: today.AddDate(0, 0, 1), NowLoc: loc}, nil
	case "1y":
		month := truncateIn(now, loc, "month")
		return analyticsRange{ID: id, Trunc: "month", Start: month.AddDate(0, -11, 0), End: month.AddDate(0, 1, 0), NowLoc: loc}, nil
	case "all":
		month := truncateIn(now, loc, "month")
		start := month
		if oldest.Valid {
			start = truncateIn(oldest.Time, loc, "month")
		}
		return analyticsRange{ID: id, Trunc: "month", Start: start, End: month.AddDate(0, 1, 0), NowLoc: loc}, nil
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
	if endDay.Before(start) {
		return analyticsRange{}, errInvalidAnalyticsRange
	}
	if endDay.After(start.AddDate(10, 0, 0)) {
		return analyticsRange{}, errInvalidAnalyticsRange
	}
	end := endDay.AddDate(0, 0, 1)
	days := int(end.Sub(start).Hours() / 24)
	if days < 1 {
		days = 1
	}
	trunc := "day"
	switch {
	case days == 1:
		trunc = "hour"
	case days > 62:
		trunc = "month"
		start = truncateIn(start, loc, "month")
		end = truncateIn(endDay, loc, "month").AddDate(0, 1, 0)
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

func parseCalendarDay(raw string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	t, err := time.ParseInLocation("2006-01-02", raw, loc)
	if err != nil || t.Format("2006-01-02") != raw {
		return time.Time{}, errInvalidAnalyticsRange
	}
	return t, nil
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
		monday := t.AddDate(0, 0, 1-weekday)
		return time.Date(monday.Year(), monday.Month(), monday.Day(), 0, 0, 0, 0, loc)
	case "month":
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
	default:
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	}
}

func bucketsFor(r analyticsRange) []time.Time {
	if r.NowLoc == nil {
		r.NowLoc = time.UTC
	}
	out := make([]time.Time, 0, 64)
	switch r.Trunc {
	case "hour":
		day := r.Start.In(r.NowLoc)
		for h := 0; h < 24; h++ {
			out = append(out, time.Date(day.Year(), day.Month(), day.Day(), h, 0, 0, 0, r.NowLoc))
		}
	case "week":
		for t := r.Start; t.Before(r.End); t = t.AddDate(0, 0, 7) {
			out = append(out, t)
		}
	case "month":
		for t := r.Start; t.Before(r.End); t = t.AddDate(0, 1, 0) {
			out = append(out, t)
		}
	default:
		for t := r.Start; t.Before(r.End); t = t.AddDate(0, 0, 1) {
			out = append(out, t)
		}
	}
	return out
}

func fillTrend(buckets []time.Time, rows []trendCount) []TrendPoint {
	counts := make(map[int64]int64, len(rows))
	for _, row := range rows {
		counts[row.Bucket.Unix()] = row.Count
	}
	out := make([]TrendPoint, 0, len(buckets))
	for _, bucket := range buckets {
		out = append(out, TrendPoint{
			T:     bucket.Format(time.RFC3339),
			Count: counts[bucket.Unix()],
		})
	}
	return out
}
