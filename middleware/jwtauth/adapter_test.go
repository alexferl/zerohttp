package jwtauth

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/storage"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// mockStorage is a simple in-memory storage implementation for testing
type mockStorage struct {
	data   map[string]mockEntry
	closed bool
}

type mockEntry struct {
	value []byte
	ttl   time.Duration
}

func newMockStorage() *mockStorage {
	return &mockStorage{
		data: make(map[string]mockEntry),
	}
}

func (m *mockStorage) Get(ctx context.Context, key string) ([]byte, bool, error) {
	entry, ok := m.data[key]
	return entry.value, ok, nil
}

func (m *mockStorage) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	m.data[key] = mockEntry{value: val, ttl: ttl}
	return nil
}

func (m *mockStorage) Delete(ctx context.Context, key string) error {
	delete(m.data, key)
	return nil
}

func (m *mockStorage) Close() error {
	m.closed = true
	return nil
}

// lockableMockStorage adds storage.Locker to the in-memory mock.
type lockableMockStorage struct {
	*mockStorage
	mu           sync.Mutex
	locks        map[string]storage.LockToken
	nextLockID   uint64
	lockCtxErr   error
	unlockCtxErr error
}

func newLockableMockStorage() *lockableMockStorage {
	return &lockableMockStorage{
		mockStorage: newMockStorage(),
		locks:       make(map[string]storage.LockToken),
	}
}

func (m *lockableMockStorage) Lock(ctx context.Context, key string, _ time.Duration) (storage.LockToken, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lockCtxErr = ctx.Err()
	if m.lockCtxErr != nil {
		return "", false, m.lockCtxErr
	}
	if _, exists := m.locks[key]; exists {
		return "", false, nil
	}
	m.nextLockID++
	token := storage.LockToken(strconv.FormatUint(m.nextLockID, 10))
	m.locks[key] = token
	return token, true, nil
}

func (m *lockableMockStorage) Unlock(ctx context.Context, key string, token storage.LockToken) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.unlockCtxErr = ctx.Err()
	if m.unlockCtxErr != nil {
		return m.unlockCtxErr
	}
	if m.locks[key] != token {
		return storage.ErrLockNotHeld
	}
	delete(m.locks, key)
	return nil
}

// failingMockStorage injects errors into individual storage operations.
type failingMockStorage struct {
	*lockableMockStorage
	lockErr error
	getErr  error
	setErr  error
}

func newFailingMockStorage() *failingMockStorage {
	return &failingMockStorage{lockableMockStorage: newLockableMockStorage()}
}

func (m *failingMockStorage) Lock(ctx context.Context, key string, ttl time.Duration) (storage.LockToken, bool, error) {
	if m.lockErr != nil {
		return "", false, m.lockErr
	}
	return m.lockableMockStorage.Lock(ctx, key, ttl)
}

func (m *failingMockStorage) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if m.getErr != nil {
		return nil, false, m.getErr
	}
	return m.lockableMockStorage.Get(ctx, key)
}

func (m *failingMockStorage) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	if m.setErr != nil {
		return m.setErr
	}
	return m.lockableMockStorage.Set(ctx, key, val, ttl)
}

func TestNewStorageAdapter(t *testing.T) {
	mock := newMockStorage()

	t.Run("default config", func(t *testing.T) {
		adapter, err := NewStorageAdapter(mock)
		zhtest.AssertNoError(t, err)
		zhtest.AssertNotNil(t, adapter)

		sa, ok := adapter.(*StorageAdapter)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "jwt:revoke:", sa.keyPrefix)
	})

	t.Run("custom prefix", func(t *testing.T) {
		adapter, err := NewStorageAdapter(mock, StorageAdapterConfig{KeyPrefix: "custom:"})
		zhtest.AssertNoError(t, err)
		zhtest.AssertNotNil(t, adapter)

		sa, ok := adapter.(*StorageAdapter)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "custom:", sa.keyPrefix)
	})

	t.Run("empty prefix uses default", func(t *testing.T) {
		adapter, err := NewStorageAdapter(mock, StorageAdapterConfig{KeyPrefix: ""})
		zhtest.AssertNoError(t, err)
		zhtest.AssertNotNil(t, adapter)

		sa, ok := adapter.(*StorageAdapter)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "jwt:revoke:", sa.keyPrefix)
	})
}

func TestStorageAdapter_Revoke(t *testing.T) {
	mock := newMockStorage()
	adapter, err := NewStorageAdapter(mock, StorageAdapterConfig{KeyPrefix: "test:"})
	zhtest.AssertNoError(t, err)
	ctx := context.Background()

	t.Run("revoke token", func(t *testing.T) {
		err := adapter.Revoke(ctx, "token-123", time.Hour)
		zhtest.AssertNoError(t, err)

		// Verify stored with correct key and value
		entry, ok := mock.data["test:token-123"]
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "1", string(entry.value))
		zhtest.AssertEqual(t, time.Hour, entry.ttl)
	})

	t.Run("revoke with different TTL", func(t *testing.T) {
		err := adapter.Revoke(ctx, "token-456", 30*time.Minute)
		zhtest.AssertNoError(t, err)

		entry, ok := mock.data["test:token-456"]
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, 30*time.Minute, entry.ttl)
	})

	t.Run("empty jti is ignored", func(t *testing.T) {
		err := adapter.Revoke(ctx, "", time.Hour)
		zhtest.AssertNoError(t, err)

		_, ok := mock.data["test:"]
		zhtest.AssertFalse(t, ok)
	})
}

func TestStorageAdapter_IsRevoked(t *testing.T) {
	mock := newMockStorage()
	adapter, err := NewStorageAdapter(mock, StorageAdapterConfig{KeyPrefix: "test:"})
	zhtest.AssertNoError(t, err)
	ctx := context.Background()

	t.Run("token is revoked", func(t *testing.T) {
		// Pre-populate revoked token
		mock.data["test:revoked-token"] = mockEntry{value: []byte("1")}

		revoked, err := adapter.IsRevoked(ctx, "revoked-token")
		zhtest.AssertNoError(t, err)
		zhtest.AssertTrue(t, revoked)
	})

	t.Run("token is not revoked", func(t *testing.T) {
		revoked, err := adapter.IsRevoked(ctx, "valid-token")
		zhtest.AssertNoError(t, err)
		zhtest.AssertFalse(t, revoked)
	})

	t.Run("empty jti is not revoked", func(t *testing.T) {
		revoked, err := adapter.IsRevoked(ctx, "")
		zhtest.AssertNoError(t, err)
		zhtest.AssertFalse(t, revoked)
	})
}

func TestStorageAdapter_IsRevokedError(t *testing.T) {
	store := newFailingMockStorage()
	store.getErr = errors.New("storage unavailable")
	adapter, err := NewStorageAdapter(store, StorageAdapterConfig{KeyPrefix: "test:"})
	zhtest.AssertNoError(t, err)

	revoked, err := adapter.IsRevoked(context.Background(), "token-123")
	zhtest.AssertFalse(t, revoked)
	zhtest.AssertErrorContains(t, err, "failed to check token revocation")
}

func TestStorageAdapter_Close(t *testing.T) {
	mock := newMockStorage()
	adapter, err := NewStorageAdapter(mock)
	zhtest.AssertNoError(t, err)

	err = adapter.Close()
	zhtest.AssertNoError(t, err)
}

func TestStorageAdapter_ConsumeUnsupported(t *testing.T) {
	adapter, err := NewStorageAdapter(newMockStorage())
	zhtest.AssertNoError(t, err)
	consumer := adapter.(*StorageAdapter)

	consumed, err := consumer.Consume(context.Background(), "token-123", time.Minute)
	zhtest.AssertFalse(t, consumed)
	zhtest.AssertTrue(t, errors.Is(err, ErrAtomicConsumeNotSupported))
	zhtest.AssertTrue(t, errors.Is(err, storage.ErrLockNotSupported))

	_, err = NewConsumingStorageAdapter(newMockStorage())
	zhtest.AssertTrue(t, errors.Is(err, ErrAtomicConsumeNotSupported))
	zhtest.AssertTrue(t, errors.Is(err, storage.ErrLockNotSupported))

	consumed, err = consumer.Consume(context.Background(), "", time.Minute)
	zhtest.AssertFalse(t, consumed)
	zhtest.AssertTrue(t, errors.Is(err, ErrTokenNotConsumable))
}

func TestStorageAdapter_ConsumeLockInProgress(t *testing.T) {
	store := newLockableMockStorage()
	consumer, err := NewConsumingStorageAdapter(store, StorageAdapterConfig{KeyPrefix: "test:"})
	zhtest.AssertNoError(t, err)

	store.locks["test:token-123:consume-lock"] = storage.LockToken("held-by-another-caller")
	consumed, err := consumer.Consume(context.Background(), "token-123", time.Minute)
	zhtest.AssertFalse(t, consumed)
	zhtest.AssertTrue(t, errors.Is(err, ErrConsumeInProgress))
}

func TestStorageAdapter_ConsumeErrors(t *testing.T) {
	ctx := context.Background()

	assertLockReleased := func(t *testing.T, store *failingMockStorage) {
		store.mu.Lock()
		held := len(store.locks)
		store.mu.Unlock()
		zhtest.AssertEqual(t, 0, held)
	}

	t.Run("lock error", func(t *testing.T) {
		store := newFailingMockStorage()
		store.lockErr = errors.New("lock unavailable")
		consumer, err := NewConsumingStorageAdapter(store, StorageAdapterConfig{KeyPrefix: "test:"})
		zhtest.AssertNoError(t, err)

		consumed, err := consumer.Consume(ctx, "token-123", time.Minute)
		zhtest.AssertFalse(t, consumed)
		zhtest.AssertErrorContains(t, err, "lock token for consumption")
	})

	t.Run("revocation check error", func(t *testing.T) {
		store := newFailingMockStorage()
		store.getErr = errors.New("read unavailable")
		consumer, err := NewConsumingStorageAdapter(store, StorageAdapterConfig{KeyPrefix: "test:"})
		zhtest.AssertNoError(t, err)

		consumed, err := consumer.Consume(ctx, "token-123", time.Minute)
		zhtest.AssertFalse(t, consumed)
		zhtest.AssertErrorContains(t, err, "failed to check token revocation")
		assertLockReleased(t, store)
	})

	t.Run("revoke error", func(t *testing.T) {
		store := newFailingMockStorage()
		store.setErr = errors.New("write unavailable")
		consumer, err := NewConsumingStorageAdapter(store, StorageAdapterConfig{KeyPrefix: "test:"})
		zhtest.AssertNoError(t, err)

		consumed, err := consumer.Consume(ctx, "token-123", time.Minute)
		zhtest.AssertFalse(t, consumed)
		zhtest.AssertErrorContains(t, err, "write unavailable")
		assertLockReleased(t, store)
	})
}

func TestStorageAdapter_ConsumeDetachesFromCanceledContext(t *testing.T) {
	store := newLockableMockStorage()
	consumer, err := NewConsumingStorageAdapter(store, StorageAdapterConfig{KeyPrefix: "test:"})
	zhtest.AssertNoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	consumed, err := consumer.Consume(ctx, "token-canceled", time.Minute)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, consumed)

	store.mu.Lock()
	lockErr := store.lockCtxErr
	unlockErr := store.unlockCtxErr
	store.mu.Unlock()
	zhtest.AssertNoError(t, lockErr)
	zhtest.AssertNoError(t, unlockErr)
}

func TestStorageAdapter_Consume(t *testing.T) {
	store := newLockableMockStorage()
	consumer, err := NewConsumingStorageAdapter(store, StorageAdapterConfig{KeyPrefix: "test:"})
	zhtest.AssertNoError(t, err)

	consumed, err := consumer.Consume(context.Background(), "token-123", time.Minute)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, consumed)

	// Consume must release the lease with the token it acquired.
	store.mu.Lock()
	held := len(store.locks)
	store.mu.Unlock()
	zhtest.AssertEqual(t, 0, held)

	consumed, err = consumer.Consume(context.Background(), "token-123", time.Minute)
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, consumed)

	revoked, err := consumer.IsRevoked(context.Background(), "token-123")
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, revoked)
}

func TestConsumingStoreAdapter(t *testing.T) {
	base := &mockTokenStore{}
	storage := newLockableMockStorage()
	revocations, err := NewConsumingStorageAdapter(storage, StorageAdapterConfig{KeyPrefix: "test:"})
	zhtest.AssertNoError(t, err)

	store := NewConsumingStoreAdapter(base, revocations)
	ctx := context.Background()
	claims := map[string]any{
		"jti": "token-123",
		"exp": float64(time.Now().Add(time.Minute).Unix()),
	}

	consumed, err := store.Consume(ctx, claims)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, consumed)

	entry, ok := storage.data["test:token-123"]
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "1", string(entry.value))
	zhtest.AssertTrue(t, entry.ttl > 50*time.Second)
	zhtest.AssertTrue(t, entry.ttl <= time.Minute)

	consumed, err = store.Consume(ctx, claims)
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, consumed)

	revoked, err := store.IsRevoked(ctx, claims)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, revoked)

	revokeClaims := map[string]any{
		"jti": "token-789",
		"exp": float64(time.Now().Add(30 * time.Second).Unix()),
	}
	zhtest.AssertNoError(t, store.Revoke(ctx, revokeClaims))

	entry, ok = storage.data["test:token-789"]
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, entry.ttl > 20*time.Second)
	zhtest.AssertTrue(t, entry.ttl <= 30*time.Second)

	revoked, err = store.IsRevoked(ctx, revokeClaims)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, revoked)

	_, err = store.Consume(ctx, map[string]any{"exp": float64(time.Now().Add(time.Minute).Unix())})
	zhtest.AssertTrue(t, errors.Is(err, ErrTokenNotConsumable))

	_, err = store.Consume(ctx, map[string]any{"jti": "token-456"})
	zhtest.AssertTrue(t, errors.Is(err, ErrTokenNotConsumable))

	consumed, err = store.Consume(ctx, map[string]any{
		"jti": "token-456",
		"exp": float64(time.Now().Add(-time.Minute).Unix()),
	})
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, consumed)

	// Revoke and IsRevoked ignore claims that cannot produce a jti and TTL.
	for _, incomplete := range []map[string]any{
		{"jti": "missing-exp"},
		{"exp": float64(time.Now().Add(time.Minute).Unix())},
		{"jti": "expired", "exp": float64(time.Now().Add(-time.Minute).Unix())},
	} {
		zhtest.AssertNoError(t, store.Revoke(ctx, incomplete))

		revoked, err := store.IsRevoked(ctx, incomplete)
		zhtest.AssertNoError(t, err)
		zhtest.AssertFalse(t, revoked)
	}

	// Close must release the revocation backend as well as the Store.
	zhtest.AssertNoError(t, store.Close())
	zhtest.AssertTrue(t, storage.closed)
}

func TestStorageAdapter_Integration(t *testing.T) {
	mock := newMockStorage()
	adapter, err := NewStorageAdapter(mock)
	zhtest.AssertNoError(t, err)
	ctx := context.Background()

	// Full flow: revoke and check
	err = adapter.Revoke(ctx, "refresh-token-1", time.Hour)
	zhtest.AssertNoError(t, err)

	revoked, err := adapter.IsRevoked(ctx, "refresh-token-1")
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, revoked)

	// Check different token is not revoked
	revoked, err = adapter.IsRevoked(ctx, "refresh-token-2")
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, revoked)
}

// Verify StorageAdapter implements RevocationStore interface
var _ RevocationStore = (*StorageAdapter)(nil)

// Verify storage.Storage interface compatibility
var _ storage.Storage = (*mockStorage)(nil)
