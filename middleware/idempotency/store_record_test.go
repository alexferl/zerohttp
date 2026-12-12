package idempotency

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/storage"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestIdempotency_MalformedRecordIsTreatedAsMiss(t *testing.T) {
	store := &malformedRecordStore{}
	handlerCalls := 0

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerCalls++
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	})
	middleware := New(Config{Store: store})(handler)

	req := zhtest.NewRequest(http.MethodPost, "/test").
		WithHeader(httpx.HeaderIdempotencyKey, "key").
		Build()
	rec := zhtest.Serve(middleware, req)

	zhtest.AssertEqual(t, http.StatusCreated, rec.Code)
	zhtest.AssertEqual(t, "created", rec.Body.String())
	zhtest.AssertEqual(t, 1, handlerCalls)
}

// malformedRecordStore returns a record written with an incompatible schema,
// which decodes with a zero status code.
type malformedRecordStore struct {
	gets int
}

func (s *malformedRecordStore) Get(context.Context, string) (Record, bool, error) {
	s.gets++
	return Record{StatusCode: 0, Body: []byte("unusable")}, true, nil
}

func (s *malformedRecordStore) Set(context.Context, string, Record, time.Duration) error {
	return nil
}

func (s *malformedRecordStore) Delete(context.Context, string) error { return nil }

func (s *malformedRecordStore) Lock(context.Context, string) (storage.LockToken, bool, error) {
	return "token", true, nil
}

func (s *malformedRecordStore) Unlock(context.Context, string, storage.LockToken) error {
	return nil
}

func (s *malformedRecordStore) Close() error { return nil }

func TestIdempotency_LegacyRecordWithoutBodyHashIsReplayed(t *testing.T) {
	store := &legacyRecordStore{}
	handlerCalls := 0

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerCalls++
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("new"))
	})
	middleware := New(Config{Store: store})(handler)

	req := zhtest.NewRequest(http.MethodPost, "/test").
		WithHeader(httpx.HeaderIdempotencyKey, "key").
		WithBody(strings.NewReader("body")).
		Build()
	rec := zhtest.Serve(middleware, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "stored", rec.Body.String())
	zhtest.AssertEqual(t, "true", rec.Header().Get(httpx.HeaderXIdempotencyReplay))
	zhtest.AssertEqual(t, 0, handlerCalls)
}

// legacyRecordStore returns a record written before BodyHash was added. Such
// records have no fingerprint and must still replay.
type legacyRecordStore struct{}

func (s *legacyRecordStore) Get(context.Context, string) (Record, bool, error) {
	return Record{StatusCode: http.StatusOK, Body: []byte("stored")}, true, nil
}

func (s *legacyRecordStore) Set(context.Context, string, Record, time.Duration) error {
	return nil
}

func (s *legacyRecordStore) Delete(context.Context, string) error { return nil }

func (s *legacyRecordStore) Lock(context.Context, string) (storage.LockToken, bool, error) {
	return "token", true, nil
}

func (s *legacyRecordStore) Unlock(context.Context, string, storage.LockToken) error {
	return nil
}

func (s *legacyRecordStore) Close() error { return nil }
