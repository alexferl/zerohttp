package storage

import (
	"context"
	"encoding/json"
	"time"
)

// Codec serializes the records stored by a middleware adapter.
type Codec interface {
	// Marshal encodes v.
	Marshal(v any) ([]byte, error)
	// Unmarshal decodes data into v.
	Unmarshal(data []byte, v any) error
}

// JSONCodec is the default Codec using encoding/json.
type JSONCodec struct{}

// Marshal encodes v as JSON.
func (JSONCodec) Marshal(v any) ([]byte, error) { return json.Marshal(v) }

// Unmarshal decodes JSON data into v.
func (JSONCodec) Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

// RecordStore is the typed key-value interface shared by middleware that
// persist serialized records, such as cache and idempotency. The caller that
// created the store owns its lifecycle and calls Close once.
type RecordStore[T any] interface {
	// Get retrieves a record by key.
	// Returns the record, true if found, and any error.
	// If not found, returns the zero value, false, and nil error.
	Get(ctx context.Context, key string) (T, bool, error)

	// Set stores a record with the given TTL.
	// A positive TTL expires the record after that duration; zero stores it
	// without expiry.
	Set(ctx context.Context, key string, value T, ttl time.Duration) error

	// Delete removes a record by key.
	Delete(ctx context.Context, key string) error

	Closer
}

// AdapterConfig holds the settings shared by record-store adapters.
type AdapterConfig struct {
	// KeyPrefix is prepended to every key.
	KeyPrefix string

	// Codec serializes records. Nil uses JSONCodec.
	Codec Codec
}

// WithDefaults returns c with a nil Codec replaced by JSONCodec. A nil or
// empty KeyPrefix is replaced by defaultPrefix.
func (c AdapterConfig) WithDefaults(defaultPrefix string) AdapterConfig {
	if c.KeyPrefix == "" {
		c.KeyPrefix = defaultPrefix
	}
	if c.Codec == nil {
		c.Codec = JSONCodec{}
	}
	return c
}

// TypedStore adapts a Storage to RecordStore[T] by prefixing keys and
// serializing values with a Codec.
type TypedStore[T any] struct {
	store     Storage
	keyPrefix string
	codec     Codec
}

// NewTypedStore creates a TypedStore. A nil Codec uses JSONCodec; the key
// prefix is used as given. Use AdapterConfig.WithDefaults to resolve a
// package-specific default prefix.
func NewTypedStore[T any](s Storage, cfg AdapterConfig) *TypedStore[T] {
	if cfg.Codec == nil {
		cfg.Codec = JSONCodec{}
	}
	return &TypedStore[T]{
		store:     s,
		keyPrefix: cfg.KeyPrefix,
		codec:     cfg.Codec,
	}
}

// prefixKey returns the backend key for key.
func (a *TypedStore[T]) prefixKey(key string) string {
	return a.keyPrefix + key
}

// Get retrieves a record by key.
func (a *TypedStore[T]) Get(ctx context.Context, key string) (T, bool, error) {
	var zero T
	data, found, err := a.store.Get(ctx, a.prefixKey(key))
	if !found || err != nil {
		return zero, false, err
	}

	var value T
	if err := a.codec.Unmarshal(data, &value); err != nil {
		return zero, false, err
	}
	return value, true, nil
}

// Set stores a record with the given TTL.
func (a *TypedStore[T]) Set(ctx context.Context, key string, value T, ttl time.Duration) error {
	data, err := a.codec.Marshal(value)
	if err != nil {
		return err
	}
	return a.store.Set(ctx, a.prefixKey(key), data, ttl)
}

// Delete removes a record by key.
func (a *TypedStore[T]) Delete(ctx context.Context, key string) error {
	return a.store.Delete(ctx, a.prefixKey(key))
}

// Close releases resources associated with the underlying storage.
func (a *TypedStore[T]) Close() error {
	return a.store.Close()
}
