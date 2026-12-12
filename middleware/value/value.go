package value

import (
	"context"
	"net/http"
)

// Key is a typed context key. Create keys with NewKey so unrelated packages
// cannot collide, even when they use the same value type.
//
//	versionKey := value.NewKey[string]("version")
//	app.Use(value.With(versionKey, "1.0.0"))
//	version, ok := value.Get(r, versionKey)
type Key[T any] struct {
	name string
}

// NewKey returns a typed context key with the given name. The name must be
// unique among the application's keys; use a package-qualified name to avoid
// collisions.
func NewKey[T any](name string) Key[T] {
	if name == "" {
		panic("value: key name must not be empty")
	}
	return Key[T]{name: name}
}

// With sets a typed key/value pair in the request context for downstream
// handlers.
func With[T any](key Key[T], val T) func(next http.Handler) http.Handler {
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
func Get[T any](r *http.Request, key Key[T]) (T, bool) {
	var zero T
	if r == nil {
		return zero, false
	}

	val := r.Context().Value(key)
	if val == nil {
		return zero, false
	}

	typed, ok := val.(T)
	if !ok {
		return zero, false
	}
	return typed, true
}
