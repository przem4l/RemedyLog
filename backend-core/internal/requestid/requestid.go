package requestid

import "context"

const Header = "X-Request-ID"

type ctxKey struct{}

// WithContext stores a request ID on the context for downstream handlers and clients.
func WithContext(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// FromContext returns the request ID previously stored with WithContext, or "".
func FromContext(ctx context.Context) string {
	if id, ok := ctx.Value(ctxKey{}).(string); ok {
		return id
	}
	return ""
}
