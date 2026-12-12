package idempotency

import (
	"context"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/storage"
)

// Codec handles serialization and deserialization of records.
type Codec = storage.Codec

// JSONCodec is the default codec using encoding/json.
type JSONCodec = storage.JSONCodec

// StorageAdapterConfig configures the StorageAdapter.
type StorageAdapterConfig struct {
	// KeyPrefix is the prefix for idempotency keys.
	// Default: "idemp:"
	KeyPrefix string

	// LockTTL is the TTL for distributed locks.
	// Default: 30s
	LockTTL time.Duration

	// Codec is the serialization codec for records.
	// Default: JSONCodec
	Codec Codec
}

// DefaultStorageAdapterConfig returns the default configuration for StorageAdapter.
func DefaultStorageAdapterConfig() StorageAdapterConfig {
	return StorageAdapterConfig{
		KeyPrefix: "idemp:",
		LockTTL:   30 * time.Second,
		Codec:     storage.JSONCodec{},
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c StorageAdapterConfig) withDefaults() StorageAdapterConfig {
	d := DefaultStorageAdapterConfig()
	if c.KeyPrefix != "" {
		d.KeyPrefix = c.KeyPrefix
	}
	if c.LockTTL != 0 {
		d.LockTTL = c.LockTTL
	}
	if c.Codec != nil {
		d.Codec = c.Codec
	}
	return d
}

// StorageAdapter wraps a storage.Storage to implement the idempotency.Store interface.
type StorageAdapter struct {
	*storage.TypedStore[Record]
	locker    storage.Locker
	keyPrefix string
	lockTTL   time.Duration
}

// NewStorageAdapter creates an idempotency.Store from a storage.Storage.
// It returns [storage.ErrNilStorage] when s is nil and
// [storage.ErrLockNotSupported] when s does not implement storage.Locker.
func NewStorageAdapter(s storage.Storage, cfg ...StorageAdapterConfig) (Store, error) {
	if s == nil {
		return nil, storage.ErrNilStorage
	}
	locker, ok := s.(storage.Locker)
	if !ok {
		return nil, storage.ErrLockNotSupported
	}

	c := DefaultStorageAdapterConfig()
	if user, ok := zconfig.SingleConfig("idempotency.NewStorageAdapter", cfg); ok {
		c = user.withDefaults()
	}

	return &StorageAdapter{
		TypedStore: storage.NewTypedStore[Record](s, storage.AdapterConfig{
			KeyPrefix: c.KeyPrefix,
			Codec:     c.Codec,
		}),
		locker:    locker,
		keyPrefix: c.KeyPrefix,
		lockTTL:   c.LockTTL,
	}, nil
}

// Lock acquires an exclusive lease for the given key.
func (a *StorageAdapter) Lock(ctx context.Context, key string) (storage.LockToken, bool, error) {
	return a.locker.Lock(ctx, a.keyPrefix+key, a.lockTTL)
}

// Unlock releases the lease for the given key only if token matches the
// current holder.
func (a *StorageAdapter) Unlock(ctx context.Context, key string, token storage.LockToken) error {
	return a.locker.Unlock(ctx, a.keyPrefix+key, token)
}

var _ Store = (*StorageAdapter)(nil)
