package storagetest_test

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/storage"
	"go.zerohttp.dev/zerohttp/v2/storage/storagetest"
)

// memoryValue is the value record of the reference in-memory implementation.
type memoryValue struct {
	value     []byte
	expiresAt time.Time
}

// memoryLock is the lock record of the reference in-memory implementation.
type memoryLock struct {
	token     storage.LockToken
	expiresAt time.Time
}

// memoryStorage is a reference implementation used to exercise the
// conformance suite. It copies values and guards every map with a mutex, which
// is the behavior the contract requires of real backends.
type memoryStorage struct {
	mu       sync.Mutex
	values   map[string]memoryValue
	locks    map[string]memoryLock
	sequence uint64
}

func newMemoryStorage() *memoryStorage {
	return &memoryStorage{
		values: make(map[string]memoryValue),
		locks:  make(map[string]memoryLock),
	}
}

func expired(at time.Time) bool {
	return !at.IsZero() && !time.Now().Before(at)
}

func (m *memoryStorage) Get(_ context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	item, ok := m.values[key]
	if !ok {
		return nil, false, nil
	}
	if expired(item.expiresAt) {
		delete(m.values, key)
		return nil, false, nil
	}
	return slices.Clone(item.value), true, nil
}

func (m *memoryStorage) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	item := memoryValue{value: slices.Clone(val)}
	if ttl > 0 {
		item.expiresAt = time.Now().Add(ttl)
	}
	m.values[key] = item
	return nil
}

func (m *memoryStorage) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.values, key)
	return nil
}

func (m *memoryStorage) Close() error {
	return nil
}

func (m *memoryStorage) Lock(_ context.Context, key string, ttl time.Duration) (storage.LockToken, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.locks[key]; ok && !expired(existing.expiresAt) {
		return "", false, nil
	}
	if ttl <= 0 {
		ttl = time.Minute
	}

	m.sequence++
	token := storage.LockToken("token-" + strconv.FormatUint(m.sequence, 10))
	m.locks[key] = memoryLock{token: token, expiresAt: time.Now().Add(ttl)}
	return token, true, nil
}

func (m *memoryStorage) Unlock(_ context.Context, key string, token storage.LockToken) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	existing, ok := m.locks[key]
	if !ok || existing.token != token {
		return storage.ErrLockNotHeld
	}
	delete(m.locks, key)
	return nil
}

func (m *memoryStorage) TTL(_ context.Context, key string) (time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	item, ok := m.values[key]
	if !ok || item.expiresAt.IsZero() || expired(item.expiresAt) {
		return 0, nil
	}
	return time.Until(item.expiresAt), nil
}

func TestMemoryStorage(t *testing.T) {
	storagetest.RunAll(t, func(t *testing.T) storage.Storage {
		return newMemoryStorage()
	})
}

func TestMemoryStorage_BaseSuite(t *testing.T) {
	storagetest.Run(t, func(t *testing.T) storage.Storage {
		return newMemoryStorage()
	})
}

func TestMemoryStorage_LockerSuite(t *testing.T) {
	storagetest.RunLocker(t, func(t *testing.T) storage.Storage {
		return newMemoryStorage()
	})
}

func TestMemoryStorage_InspectorSuite(t *testing.T) {
	storagetest.RunInspector(t, func(t *testing.T) storage.Storage {
		return newMemoryStorage()
	})
}
