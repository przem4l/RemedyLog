package requestid

import (
	"context"
	"testing"
)

func TestWithAndFromContext(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	if got := FromContext(ctx); got != "" {
		t.Fatalf("expected empty ID, got %q", got)
	}

	ctx = WithContext(ctx, "req-123")
	if got := FromContext(ctx); got != "req-123" {
		t.Fatalf("expected req-123, got %q", got)
	}
}
