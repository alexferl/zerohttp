package idempotency

import (
	"context"
	"encoding/json"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/storage"
)

// Codec handles serialization and deserialization of records.
type Codec interface {
	Marshal(v any) ([]byte, error)
	Unmarshal(data []byte, v any) error
}

// JSONCodec is the default codec using encoding/json.
type JSONCodec struct{}

func (JSONCodec) Marshal(v any) ([]byte, error)      { return json.Marshal(v) }
func (JSONCodec) Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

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
		Codec:     JSONCodec{},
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
	store     storage.Storage
	locker    storage.Locker
	keyPrefix string
	lockTTL   time.Duration
	codec     Codec
}

// NewStorageAdapter creates an idempotency.Store from a storage.Storage.
// Returns an error if the storage does not implement storage.Locker.
func NewStorageAdapter(s storage.Storage, cfg ...StorageAdapterConfig) (Store, error) {
	locker, ok := s.(storage.Locker)
	if !ok {
		return nil, storage.ErrLockNotSupported
	}

	c := DefaultStorageAdapterConfig()
	if user, ok := zconfig.SingleConfig("idempotency.NewStorageAdapter", cfg); ok {
		c = user.withDefaults()
	}

	return &StorageAdapter{
		store:     s,
		locker:    locker,
		keyPrefix: c.KeyPrefix,
		lockTTL:   c.LockTTL,
		codec:     c.Codec,
	}, nil
}

func (a *StorageAdapter) prefixKey(key string) string {
	return a.keyPrefix + key
}

// Get retrieves a cached response by key.
func (a *StorageAdapter) Get(ctx context.Context, key string) (Record, bool, error) {
	data, found, err := a.store.Get(ctx, a.prefixKey(key))
	if !found || err != nil {
		return Record{}, false, err
	}

	var rec Record
	if err := a.codec.Unmarshal(data, &rec); err != nil {
		return Record{}, false, err
	}

	return rec, true, nil
}

// Set stores a response in the cache with the given TTL.
func (a *StorageAdapter) Set(ctx context.Context, key string, rec Record, ttl time.Duration) error {
	data, err := a.codec.Marshal(rec)
	if err != nil {
		return err
	}

	return a.store.Set(ctx, a.prefixKey(key), data, ttl)
}

// Close releases resources associated with the underlying storage.
func (a *StorageAdapter) Close() error {
	return a.store.Close()
}

// Lock acquires an exclusive lease for the given key.
func (a *StorageAdapter) Lock(ctx context.Context, key string) (storage.LockToken, bool, error) {
	return a.locker.Lock(ctx, a.prefixKey(key), a.lockTTL)
}

// Unlock releases the lease for the given key only if token matches the
// current holder.
func (a *StorageAdapter) Unlock(ctx context.Context, key string, token storage.LockToken) error {
	return a.locker.Unlock(ctx, a.prefixKey(key), token)
}
