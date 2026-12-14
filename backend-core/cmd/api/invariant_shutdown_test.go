package main

import (
	"context"
	"testing"
)

// TestInvariantShutdownWithoutLogger: shutdown with no
// Logger must not panic when background jobs outlive the deadline; it falls
// back to the default logger and still returns nil.
func TestInvariantShutdownWithoutLogger(t *testing.T) {
	cfg := &apiConfig{}
	release := make(chan struct{})
	defer close(release)
	cfg.goBackground(func() { <-release })

	done, cancel := context.WithCancel(context.Background())
	cancel()

	defer func() {
		if p := recover(); p != nil {
			t.Fatalf("shutdown with a nil Logger panicked: %v", p)
		}
	}()
	if err := cfg.shutdown(done, fakeShutdowner{}); err != nil {
		t.Fatalf("shutdown = %v, want nil", err)
	}
}
