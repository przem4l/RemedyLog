package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

type fakeActiveCount struct {
	mu    sync.Mutex
	n     int64
	err   error
	calls int
}

func (f *fakeActiveCount) GetGlobalActiveTicketsCount(ctx context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if _, ok := ctx.Deadline(); !ok {
		return 0, errors.New("count query without a timeout")
	}
	return f.n, f.err
}

func (f *fakeActiveCount) set(n int64, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n, f.err = n, err
}

// TestActiveTicketsGauge: active_tickets_count is the database count, read
// again only after the TTL, and a failed read keeps the last value.
func TestActiveTicketsGauge(t *testing.T) {
	db := &fakeActiveCount{n: 7}
	clock := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	g := newActiveTicketsGauge(db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	g.now = func() time.Time { return clock }
	metric := prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "active_tickets_count", Help: "test"}, g.Value)

	if got := testutil.ToFloat64(metric); got != 7 {
		t.Fatalf("first scrape = %v, want the database count 7", got)
	}

	db.set(9, nil)
	clock = clock.Add(activeTicketsCacheTTL - time.Second)
	if got := testutil.ToFloat64(metric); got != 7 || db.calls != 1 {
		t.Fatalf("scrape within TTL = %v after %d queries, want cached 7 after 1", got, db.calls)
	}

	clock = clock.Add(time.Second)
	if got := testutil.ToFloat64(metric); got != 9 || db.calls != 2 {
		t.Fatalf("scrape after TTL = %v after %d queries, want 9 after 2", got, db.calls)
	}

	db.set(0, errors.New("db down"))
	clock = clock.Add(activeTicketsCacheTTL)
	if got := testutil.ToFloat64(metric); got != 9 || db.calls != 3 {
		t.Fatalf("scrape with a failing query = %v after %d queries, want last value 9 after 3", got, db.calls)
	}
	if got := testutil.ToFloat64(metric); got != 9 || db.calls != 3 {
		t.Fatalf("scrape right after a failure = %v after %d queries, want 9 without a new query", got, db.calls)
	}

	db.set(4, nil)
	clock = clock.Add(activeTicketsCacheTTL)
	if got := testutil.ToFloat64(metric); got != 4 {
		t.Fatalf("scrape after recovery = %v, want 4", got)
	}
}

// blockingActiveCount is a count query that blocks until release is closed
// and counts its calls.
type blockingActiveCount struct {
	calls   atomic.Int64
	entered chan struct{}
	release chan struct{}
}

func (f *blockingActiveCount) GetGlobalActiveTicketsCount(ctx context.Context) (int64, error) {
	if f.calls.Add(1) == 1 {
		close(f.entered)
	}
	select {
	case <-f.release:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	return 3, nil
}

// TestActiveTicketsGaugeConcurrentScrapes: scrapes that arrive while a
// query is running wait for it instead of starting their own, so a burst
// runs one query.
func TestActiveTicketsGaugeConcurrentScrapes(t *testing.T) {
	db := &blockingActiveCount{entered: make(chan struct{}), release: make(chan struct{})}
	g := newActiveTicketsGauge(db, nil)
	g.timeout = 10 * time.Second

	const scrapes = 50
	var started atomic.Int64
	var wg sync.WaitGroup
	for range scrapes {
		wg.Go(func() {
			started.Add(1)
			if v := g.Value(); v != 3 {
				t.Errorf("value = %v, want 3", v)
			}
		})
	}
	select {
	case <-db.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no scrape reached the query")
	}
	// Hold the query until every scrape has started, plus a moment for them
	// to reach Value, so they overlap with the running query.
	deadline := time.Now().Add(5 * time.Second)
	for started.Load() < scrapes && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	close(db.release)
	wg.Wait()
	if got := db.calls.Load(); got != 1 {
		t.Fatalf("queries = %d, want 1", got)
	}
}

// slowActiveCount fails after advancing the gauge clock by the query time.
type slowActiveCount struct {
	clock    *time.Time
	duration time.Duration
	calls    int
}

func (f *slowActiveCount) GetGlobalActiveTicketsCount(context.Context) (int64, error) {
	f.calls++
	*f.clock = f.clock.Add(f.duration)
	return 0, errors.New("db timeout")
}

// TestActiveTicketsGaugeCooldownStartsAfterQuery: the TTL counts from the
// end of a query, so a slow or failed query is followed by a full TTL
// without queries rather than by the remainder of it.
func TestActiveTicketsGaugeCooldownStartsAfterQuery(t *testing.T) {
	clock := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	db := &slowActiveCount{clock: &clock, duration: activeTicketsQueryTimeout}
	g := newActiveTicketsGauge(db, nil)
	g.now = func() time.Time { return clock }

	g.Value()
	queryEnd := clock
	since := activeTicketsCacheTTL - activeTicketsQueryTimeout
	clock = queryEnd.Add(since)
	g.Value()
	if db.calls != 1 {
		t.Fatalf("queries = %d %v after the failed query ended, want 1 (TTL counts from the query end)", db.calls, since)
	}
	clock = queryEnd.Add(activeTicketsCacheTTL)
	g.Value()
	if db.calls != 2 {
		t.Fatalf("queries = %d one TTL after the failed query ended, want 2", db.calls)
	}
}
