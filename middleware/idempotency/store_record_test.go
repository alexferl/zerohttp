package idempotency

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/storage"
	"github.com/alexferl/zerohttp/zhtest"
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

func (s *malformedRecordStore) Lock(context.Context, string) (storage.LockToken, bool, error) {
	return "token", true, nil
}

func (s *malformedRecordStore) Unlock(context.Context, string, storage.LockToken) error {
	return nil
}

func (s *malformedRecordStore) Close() error { return nil }
