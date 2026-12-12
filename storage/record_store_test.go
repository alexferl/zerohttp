package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

type memoryStorage struct {
	data   map[string][]byte
	closed bool
}

func newMemoryStorage() *memoryStorage {
	return &memoryStorage{data: make(map[string][]byte)}
}

func (m *memoryStorage) Get(_ context.Context, key string) ([]byte, bool, error) {
	val, ok := m.data[key]
	return val, ok, nil
}

func (m *memoryStorage) Set(_ context.Context, key string, val []byte, _ time.Duration) error {
	m.data[key] = append([]byte(nil), val...)
	return nil
}

func (m *memoryStorage) Delete(_ context.Context, key string) error {
	delete(m.data, key)
	return nil
}

func (m *memoryStorage) Close() error {
	m.closed = true
	return nil
}

type testRecord struct {
	Name  string
	Count int
}

func TestTypedStore_RoundTrip(t *testing.T) {
	ctx := context.Background()
	backend := newMemoryStorage()
	store := NewTypedStore[testRecord](backend, AdapterConfig{KeyPrefix: "test:"})

	want := testRecord{Name: "alpha", Count: 3}
	zhtest.AssertNoError(t, store.Set(ctx, "key", want, time.Minute))
	zhtest.AssertTrue(t, len(backend.data["test:key"]) > 0)

	got, found, err := store.Get(ctx, "key")
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, found)
	zhtest.AssertEqual(t, want, got)

	zhtest.AssertNoError(t, store.Delete(ctx, "key"))
	_, found, err = store.Get(ctx, "key")
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, found)

	zhtest.AssertNoError(t, store.Close())
	zhtest.AssertTrue(t, backend.closed)
}

func TestTypedStore_MissingKeyReturnsZeroValue(t *testing.T) {
	store := NewTypedStore[testRecord](newMemoryStorage(), AdapterConfig{})

	got, found, err := store.Get(context.Background(), "missing")
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, found)
	zhtest.AssertEqual(t, testRecord{}, got)
}

func TestTypedStore_UnmarshalError(t *testing.T) {
	backend := newMemoryStorage()
	backend.data["bad"] = []byte("not json")
	store := NewTypedStore[testRecord](backend, AdapterConfig{})

	_, found, err := store.Get(context.Background(), "bad")
	zhtest.AssertError(t, err)
	zhtest.AssertFalse(t, found)
}

type prefixCodec struct{}

func (prefixCodec) Marshal(any) ([]byte, error) {
	return []byte("CUSTOM"), nil
}

func (prefixCodec) Unmarshal(data []byte, v any) error {
	if rec, ok := v.(*testRecord); ok && string(data) == "CUSTOM" {
		rec.Name = "decoded"
	}
	return nil
}

func TestTypedStore_CustomCodec(t *testing.T) {
	ctx := context.Background()
	backend := newMemoryStorage()
	store := NewTypedStore[testRecord](backend, AdapterConfig{Codec: prefixCodec{}})

	zhtest.AssertNoError(t, store.Set(ctx, "key", testRecord{}, 0))
	zhtest.AssertEqual(t, "CUSTOM", string(backend.data["key"]))

	got, found, err := store.Get(ctx, "key")
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, found)
	zhtest.AssertEqual(t, "decoded", got.Name)
}

func TestAdapterConfig_WithDefaults(t *testing.T) {
	got := (AdapterConfig{}).WithDefaults("prefix:")
	zhtest.AssertEqual(t, "prefix:", got.KeyPrefix)
	_, ok := got.Codec.(JSONCodec)
	zhtest.AssertTrue(t, ok)

	got = (AdapterConfig{KeyPrefix: "custom:", Codec: prefixCodec{}}).WithDefaults("prefix:")
	zhtest.AssertEqual(t, "custom:", got.KeyPrefix)
	_, ok = got.Codec.(prefixCodec)
	zhtest.AssertTrue(t, ok)
}

func TestErrNilStorage(t *testing.T) {
	zhtest.AssertTrue(t, errors.Is(ErrNilStorage, ErrNilStorage))
}
