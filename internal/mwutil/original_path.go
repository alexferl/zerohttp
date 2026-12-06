package mwutil

import (
	"context"
	"net/http"
	"net/url"
)

type originalPathKey struct{}

// WithOriginalPath stores the public request path in ctx before a middleware
// rewrites r.URL.Path, for example during API version negotiation.
func WithOriginalPath(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, originalPathKey{}, path)
}

// OriginalPath returns the public request path stored by WithOriginalPath.
// When no path is stored, it falls back to the path from r.RequestURI, which
// remains the request target as sent by the client even after a middleware
// rewrites r.URL.Path. This lets middleware that logs after the request (and
// therefore does not share the context set by an inner middleware) still see
// the public path. It falls back to r.URL.Path only when RequestURI is empty
// or cannot be parsed, such as for client-side requests.
func OriginalPath(r *http.Request) string {
	if path, ok := r.Context().Value(originalPathKey{}).(string); ok && path != "" {
		return path
	}
	if r.RequestURI != "" {
		if u, err := url.ParseRequestURI(r.RequestURI); err == nil && u.Path != "" {
			return u.Path
		}
	}
	if r.URL == nil || r.URL.Path == "" {
		return "/"
	}
	return r.URL.Path
}
