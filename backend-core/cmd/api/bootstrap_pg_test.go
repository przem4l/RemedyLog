package main

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/przem4l/remedylog/internal/database"
)

// TestBootstrapAdminConcurrentStartPG: two replicas start on an empty users
// table at the same time. Exactly one admin is created and both starts
// succeed (the loser skips instead of failing run).
func TestBootstrapAdminConcurrentStartPG(t *testing.T) {
	db := openTxTestDB(t)
	if _, err := db.Exec(`DELETE FROM users`); err != nil {
		t.Fatalf("empty users: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Each actor's CountUsers holds until the other actor has counted too
	// (the race) or is waiting on an advisory lock (the race is serialized),
	// so the two bootstraps overlap in time.
	var mu sync.Mutex
	counted := 0
	overlap := func() bool {
		mu.Lock()
		both := counted >= 2
		mu.Unlock()
		if both {
			return true
		}
		var waiting bool
		err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND NOT granted)`).Scan(&waiting)
		return err == nil && waiting
	}
	var overlapped [2]bool
	runner := func(i int) txRunner {
		base := bootstrapTxRunner(db)
		return func(ctx context.Context, fn func(database.Querier) error) error {
			return base(ctx, func(q database.Querier) error {
				return fn(countHook{Querier: q, onCount: func() {
					mu.Lock()
					counted++
					mu.Unlock()
					deadline := time.Now().Add(10 * time.Second)
					for time.Now().Before(deadline) {
						if overlap() {
							overlapped[i] = true
							return
						}
						time.Sleep(10 * time.Millisecond)
					}
				}})
			})
		}
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Go(func() {
			<-start
			errs[i] = bootstrapAdmin(context.Background(), runner(i), bootstrapEmail, bootstrapPass, logger)
		})
	}
	close(start)
	wg.Wait()

	if !overlapped[0] && !overlapped[1] {
		t.Fatal("the two bootstraps never overlapped; the test proves nothing")
	}
	for i, err := range errs {
		if err != nil {
			t.Errorf("bootstrap %d: %v", i, err)
		}
	}
	var admins int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users WHERE role = 'admin'`).Scan(&admins); err != nil {
		t.Fatalf("count admins: %v", err)
	}
	if admins != 1 {
		t.Errorf("admins = %d, want 1", admins)
	}
}

type countHook struct {
	database.Querier
	onCount func()
}

func (c countHook) CountUsers(ctx context.Context) (int64, error) {
	n, err := c.Querier.CountUsers(ctx)
	c.onCount()
	return n, err
}
