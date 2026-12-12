package value

import (
	"context"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestWithValue(t *testing.T) {
	key := NewKey[string]("testKey")
	const value = "testValue"

	// Next handler verifies value is correctly set in context
	handler := With(key, value)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := Get(r, key)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, value, got)
		w.WriteHeader(http.StatusOK)
	}))

	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
}

func TestGetContextValue_Found(t *testing.T) {
	stringKey := NewKey[string]("stringKey")
	intKey := NewKey[int]("intKey")
	req := zhtest.NewRequest(http.MethodGet, "/").Build()

	handler := With(stringKey, "hello")(
		With(intKey, 42)(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				str, ok := Get(r, stringKey)
				zhtest.AssertTrue(t, ok)
				zhtest.AssertEqual(t, "hello", str)

				num, ok := Get(r, intKey)
				zhtest.AssertTrue(t, ok)
				zhtest.AssertEqual(t, 42, num)
			}),
		),
	)

	zhtest.Serve(handler, req)
}

func TestGetContextValue_NotFound(t *testing.T) {
	missingKey := NewKey[string]("missingKey")
	req := zhtest.NewRequest(http.MethodGet, "/").Build()

	got, ok := Get(req, missingKey)
	zhtest.AssertFalse(t, ok)
	var zero string
	zhtest.AssertEqual(t, zero, got)
}

func TestGetContextValue_WrongType(t *testing.T) {
	intKey := NewKey[int]("intKey")
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	req = req.WithContext(context.WithValue(req.Context(), intKey, "stringValue"))

	got, ok := Get(req, intKey)
	zhtest.AssertFalse(t, ok)
	zhtest.AssertEqual(t, 0, got)
}

func TestGetContextValue_NilPointer(t *testing.T) {
	key := NewKey[*string]("ptrKey")
	req := zhtest.NewRequest(http.MethodGet, "/").Build()

	handler := With(key, (*string)(nil))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := Get(r, key)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertNil(t, got)
	}))

	zhtest.Serve(handler, req)
}

func TestWithNamedKeysDoNotCollide(t *testing.T) {
	keyA := NewKey[string]("a")
	keyB := NewKey[string]("b")

	handler := With(keyA, "value")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := Get(r, keyA)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "value", got)

		_, ok = Get(r, keyB)
		zhtest.AssertFalse(t, ok)
		w.WriteHeader(http.StatusOK)
	}))

	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.Serve(handler, req)
	zhtest.AssertWith(t, w).Status(http.StatusOK)
}

func TestNewKeyRejectsEmptyName(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = NewKey[string]("")
	})
}

func TestGetNilRequest(t *testing.T) {
	got, ok := Get[string](nil, NewKey[string]("key"))
	zhtest.AssertFalse(t, ok)
	zhtest.AssertEqual(t, "", got)
}
