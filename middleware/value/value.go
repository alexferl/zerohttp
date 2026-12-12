package value

import (
	"context"
	"net/http"
)

// Key is a typed context key. Use a package-level Key value instead of a
// string so unrelated middleware and handlers cannot collide.
//
//	var versionKey value.Key[string]
//
//	app.Use(value.With(versionKey, "1.0.0"))
//
//	version, ok := value.Get[string](r, versionKey)
type Key[T any] struct{}

// With sets a key/value pair in the request context for downstream handlers.
// Prefer a typed Key over a string key to avoid collisions.
func With(key, val any) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			r = r.WithContext(context.WithValue(r.Context(), key, val))
			next.ServeHTTP(w, r)
		}
		return http.HandlerFunc(fn)
	}
}

// Get retrieves a typed value from the request context.
// Returns the value and true if found and correctly typed, zero value and false otherwise.
// A nil request returns the zero value and false.
func Get[T any](r *http.Request, key any) (T, bool) {
	var zero T
	if r == nil {
		return zero, false
	}

	val := r.Context().Value(key)
	if val == nil {
		return zero, false
	}

	if typed, ok := val.(T); ok {
		return typed, true
	}

	return zero, false
}
