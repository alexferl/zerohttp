package cache

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/zhtest"
)

func TestCache_MalformedRecordIsTreatedAsMiss(t *testing.T) {
	store := &malformedRecordStore{}
	handlerCalls := 0

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerCalls++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("fresh"))
	})
	middleware := New(Config{Store: store})(handler)

	rec := zhtest.Serve(middleware, zhtest.NewRequest(http.MethodGet, "/test").Build())

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "fresh", rec.Body.String())
	zhtest.AssertEqual(t, 1, handlerCalls)
}

// malformedRecordStore simulates a store written with an incompatible schema.
// The metadata record is readable, but the variant record decodes with a zero
// status code.
type malformedRecordStore struct {
	gets int
}

func (s *malformedRecordStore) Get(context.Context, string) (Record, bool, error) {
	s.gets++
	if s.gets == 1 {
		return newMetaRecord(nil), true, nil
	}
	return Record{StatusCode: 0, Body: []byte("unusable")}, true, nil
}

func (s *malformedRecordStore) Set(context.Context, string, Record, time.Duration) error {
	return nil
}

func (s *malformedRecordStore) Delete(context.Context, string) error { return nil }

func (s *malformedRecordStore) Close() error { return nil }
