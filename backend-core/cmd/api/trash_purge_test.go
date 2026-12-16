package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"go.uber.org/mock/gomock"
)

// TestPurgeExpiredTrashStopsWhenContextEnds: once the purge context is
// cancelled (shutdown), no further ticket is deleted.
func TestPurgeExpiredTrashStopsWhenContextEnds(t *testing.T) {
	ctrl := gomock.NewController(t)
	db := dbmock.NewMockQuerier(ctrl)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	expired := []database.Ticket{{ID: uuid.New()}, {ID: uuid.New()}, {ID: uuid.New()}}
	db.EXPECT().ListExpiredDeletedTickets(gomock.Any(), gomock.Any()).Return(expired, nil)
	db.EXPECT().GetAttachmentsForTicket(gomock.Any(), expired[0].ID).Return(nil, nil)
	db.EXPECT().DeleteTicket(gomock.Any(), expired[0].ID).DoAndReturn(
		func(context.Context, uuid.UUID) (int64, error) {
			cancel()
			return 1, nil
		},
	)

	cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	cfg.purgeExpiredTrash(ctx)
}

type purgeCtxKey struct{}

// TestTrashPurgeLoopUsesLoopContext: every run of the loop, including the
// ticker runs, gets the loop context, so shutdown cancels a purge in flight.
func TestTrashPurgeLoopUsesLoopContext(t *testing.T) {
	ctrl := gomock.NewController(t)
	db := dbmock.NewMockQuerier(ctrl)
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), purgeCtxKey{}, "loop"))
	defer cancel()

	runs := make(chan any, 8)
	db.EXPECT().ListExpiredDeletedTickets(gomock.Any(), gomock.Any()).DoAndReturn(
		func(c context.Context, _ sql.NullTime) ([]database.Ticket, error) {
			runs <- c.Value(purgeCtxKey{})
			return nil, nil
		},
	).AnyTimes()

	cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	done := make(chan struct{})
	go func() {
		defer close(done)
		cfg.runTrashPurgeEvery(ctx, time.Millisecond)
	}()

	for i := range 3 {
		select {
		case v := <-runs:
			if v != "loop" {
				t.Errorf("run %d: purge context is not the loop context", i)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("run %d did not happen", i)
		}
	}
	cancel()
	<-done
}

// TestPurgeExpiredTrashPassHasTimeout: one purge pass runs under a deadline
// of at most trashPurgePassTimeout, shorter than the loop interval, so a
// hung database or object store call cannot hold the purge lock and its
// connection forever.
func TestPurgeExpiredTrashPassHasTimeout(t *testing.T) {
	if trashPurgePassTimeout >= trashPurgeInterval {
		t.Fatalf("pass timeout %v is not below the interval %v", trashPurgePassTimeout, trashPurgeInterval)
	}
	ctrl := gomock.NewController(t)
	db := dbmock.NewMockQuerier(ctrl)
	db.EXPECT().ListExpiredDeletedTickets(gomock.Any(), gomock.Any()).DoAndReturn(
		func(c context.Context, _ sql.NullTime) ([]database.Ticket, error) {
			deadline, ok := c.Deadline()
			if !ok {
				t.Error("purge pass has no deadline")
			} else if left := time.Until(deadline); left > trashPurgePassTimeout {
				t.Errorf("purge pass deadline in %v, want at most %v", left, trashPurgePassTimeout)
			}
			return nil, nil
		},
	)
	cfg := &apiConfig{DB: db, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	cfg.purgeExpiredTrash(context.Background())
}

// TestStartTrashPurgeLoopStopWaits: stop cancels the loop and returns once
// the loop has exited, so run can close the database after it; a loop that
// does not exit is waited for only until the wait context ends.
func TestStartTrashPurgeLoopStopWaits(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("waits for the loop to exit", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := dbmock.NewMockQuerier(ctrl)
		listing := make(chan struct{})
		var exited atomic.Bool
		db.EXPECT().ListExpiredDeletedTickets(gomock.Any(), gomock.Any()).DoAndReturn(
			func(c context.Context, _ sql.NullTime) ([]database.Ticket, error) {
				close(listing)
				<-c.Done()
				// A slow return after cancel: stop must still wait for it.
				time.Sleep(100 * time.Millisecond)
				exited.Store(true)
				return nil, c.Err()
			},
		)
		cfg := &apiConfig{DB: db, Logger: logger}
		stop := cfg.startTrashPurgeLoop(context.Background())
		<-listing
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := stop(waitCtx); err != nil {
			t.Fatalf("stop = %v, want nil", err)
		}
		if !exited.Load() {
			t.Fatal("stop returned before the purge pass ended")
		}
	})

	t.Run("bounded by the wait context", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := dbmock.NewMockQuerier(ctrl)
		listing := make(chan struct{})
		release := make(chan struct{})
		db.EXPECT().ListExpiredDeletedTickets(gomock.Any(), gomock.Any()).DoAndReturn(
			func(context.Context, sql.NullTime) ([]database.Ticket, error) {
				close(listing)
				<-release // ignores cancellation
				return nil, nil
			},
		)
		cfg := &apiConfig{DB: db, Logger: logger}
		stop := cfg.startTrashPurgeLoop(context.Background())
		<-listing
		waitCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		start := time.Now()
		err := stop(waitCtx)
		close(release)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("stop = %v, want context.DeadlineExceeded", err)
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("stop returned after %v", elapsed)
		}
	})

	// server.Shutdown may use up the shared shutdown context, so stop can
	// get an expired waitCtx after the loop has already exited. That is a
	// clean stop, not a deadline error.
	t.Run("loop already exited, wait context expired", func(t *testing.T) {
		ctx, cancelParent := context.WithCancel(context.Background())
		cfg := &apiConfig{Logger: logger}
		stop := cfg.startTrashPurgeLoop(ctx)
		cancelParent()
		if err := stop(context.Background()); err != nil {
			t.Fatalf("first stop = %v, want nil", err)
		}
		expired, cancel := context.WithCancel(context.Background())
		cancel()
		for i := range 200 {
			if err := stop(expired); err != nil {
				t.Fatalf("stop #%d with expired waitCtx = %v, want nil", i, err)
			}
		}
	})
}
