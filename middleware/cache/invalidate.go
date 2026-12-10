package cache

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// Invalidate removes the cache metadata and every stored Vary variant for u.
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
	if err := deleteVariants(ctx, store, getBaseCacheKey(r)); err != nil {
		return fmt.Errorf("cache: invalidate %s: %w", target.Redacted(), err)
	}
	return nil
}

// deleteVariants deletes the metadata record for base and every variant key it
// lists. All variants are attempted even when some deletes fail.
func deleteVariants(ctx context.Context, store Store, base string) error {
	metaKey := metaCacheKey(base)
	meta, found, err := store.Get(ctx, metaKey)
	if err != nil {
		return err
	}

	var errs []error
	if found {
		for _, key := range metaVariants(meta) {
			if delErr := store.Delete(ctx, key); delErr != nil {
				errs = append(errs, delErr)
			}
		}
	}
	if delErr := store.Delete(ctx, metaKey); delErr != nil {
		errs = append(errs, delErr)
	}
	return errors.Join(errs...)
}
