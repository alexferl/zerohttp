package mwutil

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

type originalPathKey struct{}

type escapedPathKey struct{}

// WithOriginalPath stores the public request path in ctx before a middleware
// rewrites r.URL.Path, for example during API version negotiation.
//
// The original path is decoded and is intended for logging and canonicalization.
// Do not use it for authorization or path-based security decisions; use
// [EscapedPath] for those.
func WithOriginalPath(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, originalPathKey{}, path)
}

// WithEscapedPath stores the escaped public request path in ctx before a
// middleware rewrites r.URL.Path. It preserves the path spelling that the
// router matches, including encoded slashes.
func WithEscapedPath(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, escapedPathKey{}, path)
}

// OriginalPath returns the public request path stored by WithOriginalPath.
// When no path is stored, it falls back to the path from r.RequestURI, which
// remains the request target as sent by the client even after a middleware
// rewrites r.URL.Path. This lets middleware that logs after the request (and
// therefore does not share the context set by an inner middleware) still see
// the public path. It falls back to r.URL.Path only when RequestURI is empty
// or cannot be parsed, such as for client-side requests.
//
// OriginalPath returns a decoded path. Do not use it for authorization or
// path-based security decisions; use [EscapedPath] for those.
func OriginalPath(r *http.Request) string {
	if path, ok := r.Context().Value(originalPathKey{}).(string); ok && path != "" {
		return path
	}
	if path := decodedRequestURIPath(r.RequestURI); path != "" {
		return path
	}
	if r.URL == nil || r.URL.Path == "" {
		return "/"
	}
	return r.URL.Path
}

// decodedRequestURIPath extracts the decoded path from an origin-form request
// target without allocating for the common case. RequestURI stays the
// client-facing target after a middleware rewrites URL.Path, so it is the
// fallback source of the public path. Absolute-form and other targets keep
// using url.ParseRequestURI so their semantics do not change.
func decodedRequestURIPath(requestURI string) string {
	if requestURI == "" {
		return ""
	}

	target, _, _ := strings.Cut(requestURI, "?")
	if !strings.HasPrefix(target, "/") {
		u, err := url.ParseRequestURI(requestURI)
		if err != nil {
			return ""
		}
		return u.Path
	}

	// PathUnescape returns target unchanged when it has no escape sequences,
	// so the common case performs no allocation.
	path, err := url.PathUnescape(target)
	if err != nil {
		return ""
	}
	return path
}

// EscapedPath returns the escaped request path that the router matches. It
// prefers the path stored by WithEscapedPath, which preserves the original
// spelling across version rewrites, then r.URL.EscapedPath(). It falls back to
// the escaped RequestURI when the URL is unavailable.
//
// Use EscapedPath for authorization and every path-based inclusion or exclusion
// decision. Encoded slashes such as %2F stay escaped, so they cannot make a
// protected path look like an excluded prefix.
func EscapedPath(r *http.Request) string {
	if path, ok := r.Context().Value(escapedPathKey{}).(string); ok && path != "" {
		return path
	}
	if r.URL != nil {
		if path := r.URL.EscapedPath(); path != "" {
			return path
		}
	}
	if r.RequestURI != "" {
		if u, err := url.ParseRequestURI(r.RequestURI); err == nil {
			if path := u.EscapedPath(); path != "" {
				return path
			}
		}
	}
	return "/"
}
