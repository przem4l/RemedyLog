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
