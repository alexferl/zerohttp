package cache

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// Invalidate removes the cache metadata for u, making every stored Vary
// variant unreachable. Variant records expire according to their own TTL.
//
// The URL must be absolute and its host, path, and query must match the
// incoming request. Invalidating a URL that was never cached is a no-op.
func Invalidate(ctx context.Context, store Store, u *url.URL) error {
	if store == nil {
		return errors.New("cache: invalidate requires a store")
	}
	if u == nil || u.Scheme == "" || u.Host == "" {
		return errors.New("cache: invalidate requires an absolute URL")
	}

	target := *u
	if target.Path == "" {
		target.Path = "/"
	}

	r := &http.Request{
		Method: http.MethodGet,
		Host:   target.Host,
		URL:    &target,
	}
	if err := store.Delete(ctx, metaCacheKey(getBaseCacheKey(r))); err != nil {
		return fmt.Errorf("cache: invalidate %s: %w", target.Redacted(), err)
	}
	return nil
}
