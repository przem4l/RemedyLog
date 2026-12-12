package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
)

// TestWaitBackground: shutdown waits for jobs started by goBackground. While
// a job runs, a done context ends the wait with its error; once the job is
// released, the wait returns nil only after the job has returned.
func TestWaitBackground(t *testing.T) {
	for _, hooked := range []bool{false, true} {
		name := map[bool]string{false: "plain goroutine", true: "runBackground hook"}[hooked]
		t.Run(name, func(t *testing.T) {
			cfg := &apiConfig{}
			if hooked {
				cfg.runBackground = func(fn func()) { go fn() }
			}
			release := make(chan struct{})
			var finished atomic.Bool
			cfg.goBackground(func() {
				<-release
				finished.Store(true)
			})

			expired, cancel := context.WithCancel(context.Background())
			cancel()
			if err := cfg.waitBackground(expired); !errors.Is(err, context.Canceled) {
				t.Fatalf("wait with a done context while the job runs = %v, want context.Canceled", err)
			}
			if finished.Load() {
				t.Fatal("job finished before release")
			}

			close(release)
			if err := cfg.waitBackground(context.Background()); err != nil {
				t.Fatalf("wait = %v, want nil", err)
			}
			if !finished.Load() {
				t.Fatal("waitBackground returned before the job finished")
			}
		})
	}
}

type fakeShutdowner struct{ err error }

func (f fakeShutdowner) Shutdown(context.Context) error { return f.err }

// TestShutdownWaitsOnlyAfterCleanServerStop: a failed server.Shutdown can
// leave handlers running that still call goBackground, and a WaitGroup must
// not be waited on while Add can race with it. So shutdown waits for
// background jobs only when the server stopped cleanly. A job is kept running
// and the context is already done, so a wait shows up as the deadline warning.
func TestShutdownWaitsOnlyAfterCleanServerStop(t *testing.T) {
	for _, tc := range []struct {
		name     string
		stopErr  error
		wantWait bool
	}{
		{"server stopped cleanly", nil, true},
		{"server shutdown failed", errors.New("handlers still active"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			cfg := &apiConfig{Logger: slog.New(slog.NewJSONHandler(&logs, nil))}
			release := make(chan struct{})
			defer close(release)
			cfg.goBackground(func() { <-release })

			done, cancel := context.WithCancel(context.Background())
			cancel()
			err := cfg.shutdown(done, fakeShutdowner{err: tc.stopErr})

			if tc.stopErr == nil && err != nil {
				t.Fatalf("shutdown = %v, want nil", err)
			}
			if tc.stopErr != nil && !errors.Is(err, tc.stopErr) {
				t.Fatalf("shutdown = %v, want it to wrap %v", err, tc.stopErr)
			}
			if waited := strings.Contains(logs.String(), "Background jobs still running"); waited != tc.wantWait {
				t.Fatalf("waited for background jobs = %v, want %v; logs=%s", waited, tc.wantWait, logs.String())
			}
		})
	}
}
