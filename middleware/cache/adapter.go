package cache

import (
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/storage"
)

// Codec handles serialization and deserialization of cache records.
type Codec = storage.Codec

// JSONCodec is the default codec using encoding/json.
type JSONCodec = storage.JSONCodec

// StorageAdapterConfig configures the StorageAdapter.
type StorageAdapterConfig struct {
	// KeyPrefix is the prefix for cache keys.
	// Default: "cache:"
	KeyPrefix string

	// Codec is the serialization codec for cache records.
	// Default: JSONCodec
	Codec Codec
}

// DefaultStorageAdapterConfig returns the default configuration for StorageAdapter.
func DefaultStorageAdapterConfig() StorageAdapterConfig {
	return StorageAdapterConfig{
		KeyPrefix: "cache:",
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
	if c.Codec != nil {
		d.Codec = c.Codec
	}
	return d
}

// StorageAdapter wraps a storage.Storage to implement the cache.Store interface.
type StorageAdapter struct {
	*storage.TypedStore[Record]
}

// NewStorageAdapter creates a cache.Store from a storage.Storage.
// It returns [storage.ErrNilStorage] when s is nil.
func NewStorageAdapter(s storage.Storage, cfg ...StorageAdapterConfig) (Store, error) {
	if s == nil {
		return nil, storage.ErrNilStorage
	}

	c := DefaultStorageAdapterConfig()
	if user, ok := zconfig.SingleConfig("cache.NewStorageAdapter", cfg); ok {
		c = user.withDefaults()
	}

	return &StorageAdapter{
		TypedStore: storage.NewTypedStore[Record](s, storage.AdapterConfig{
			KeyPrefix: c.KeyPrefix,
			Codec:     c.Codec,
		}),
	}, nil
}

var _ Store = (*StorageAdapter)(nil)
