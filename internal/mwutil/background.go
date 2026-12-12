package mwutil

import "context"

// backgroundRefreshKey marks a request created by a cache background refresh.
type backgroundRefreshKey struct{}

// WithBackgroundRefresh marks ctx as belonging to a background cache refresh.
// The cache middleware uses it so downstream middleware can distinguish a
// refresh from a client request.
func WithBackgroundRefresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, backgroundRefreshKey{}, true)
}

// IsBackgroundRefresh reports whether ctx belongs to a background cache
// refresh.
func IsBackgroundRefresh(ctx context.Context) bool {
	marked, _ := ctx.Value(backgroundRefreshKey{}).(bool)
	return marked
}
