package idempotency

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// trackingWriter records whether the client response has been written.
type trackingWriter struct {
	*httptest.ResponseRecorder
	wrote bool
}

func (w *trackingWriter) WriteHeader(code int) {
	w.wrote = true
	w.ResponseRecorder.WriteHeader(code)
}

func (w *trackingWriter) Write(p []byte) (int, error) {
	w.wrote = true
	return w.ResponseRecorder.Write(p)
}

// orderingStore records whether the response was written before the record
// was persisted.
type orderingStore struct {
	*MemoryStore
	writer   *trackingWriter
	sawWrite bool
}

func (s *orderingStore) Set(ctx context.Context, key string, record Record, ttl time.Duration) error {
	s.sawWrite = s.writer.wrote
	return s.MemoryStore.Set(ctx, key, record, ttl)
}

func TestIdempotency_PersistsRecordBeforeWritingResponse(t *testing.T) {
	store := &orderingStore{MemoryStore: NewMemoryStore(100)}
	writer := &trackingWriter{ResponseRecorder: httptest.NewRecorder()}
	store.writer = writer

	middleware := New(Config{Store: store})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	}))

	req := zhtest.NewRequest(http.MethodPost, "/").
		WithHeader(httpx.HeaderIdempotencyKey, "key").
		Build()
	middleware.ServeHTTP(writer, req)

	zhtest.AssertFalse(t, store.sawWrite)
	zhtest.AssertEqual(t, http.StatusCreated, writer.Code)
	zhtest.AssertEqual(t, "created", writer.Body.String())
}

// countingStore counts record writes without changing their behavior.
type countingStore struct {
	*MemoryStore
	sets atomic.Int32
}

func (s *countingStore) Set(ctx context.Context, key string, record Record, ttl time.Duration) error {
	s.sets.Add(1)
	return s.MemoryStore.Set(ctx, key, record, ttl)
}

func TestIdempotency_OversizedResponseStreamsWithoutRecord(t *testing.T) {
	store := &countingStore{MemoryStore: NewMemoryStore(100)}
	writer := &trackingWriter{ResponseRecorder: httptest.NewRecorder()}
	streamedDuringHandler := false

	middleware := New(Config{
		Store:           store,
		MaxResponseSize: new(int64(4)),
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
		streamedDuringHandler = writer.wrote
	}))

	req := zhtest.NewRequest(http.MethodPost, "/").
		WithHeader(httpx.HeaderIdempotencyKey, "key").
		Build()
	middleware.ServeHTTP(writer, req)

	zhtest.AssertTrue(t, streamedDuringHandler)
	zhtest.AssertEqual(t, http.StatusOK, writer.Code)
	zhtest.AssertEqual(t, "hello world", writer.Body.String())
	zhtest.AssertEqual(t, int32(0), store.sets.Load())
}

func TestReadRequestBody_ZeroMeansUnlimited(t *testing.T) {
	body := bytes.Repeat([]byte("x"), 1024*1024+1)
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))

	got, tooLarge, err := readRequestBody(req, 0)
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, tooLarge)
	zhtest.AssertEqual(t, len(body), len(got))

	rest, err := io.ReadAll(req.Body)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, len(body), len(rest))
}

func TestIdempotency_StoreFailureStillWritesResponse(t *testing.T) {
	store := &errorStore{failSet: true}
	writer := httptest.NewRecorder()

	middleware := New(Config{Store: store})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))

	req := zhtest.NewRequest(http.MethodPost, "/").
		WithHeader(httpx.HeaderIdempotencyKey, "key").
		Build()
	middleware.ServeHTTP(writer, req)

	zhtest.AssertEqual(t, http.StatusOK, writer.Code)
	zhtest.AssertEqual(t, "ok", writer.Body.String())
}
