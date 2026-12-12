// Package storage provides a shared storage interface for middleware backends.
//
// This package defines the Storage interface that users implement to provide
// custom storage backends (Redis, PostgreSQL, etc.) for middlewares like cache
// and idempotency.
//
// # Contract
//
// Implementations must follow these rules. The [storagetest] package checks
// them with a conformance suite.
//
//   - Concurrency: a backend is safe for concurrent use by multiple goroutines.
//     One instance may be shared by several middleware and handlers.
//   - Values: Set copies val before retaining it, and Get returns bytes that
//     the caller may modify without changing the stored value. Backends that
//     keep values in memory must copy on both paths; remote backends copy
//     naturally over the wire.
//   - Keys: keys are opaque, case-sensitive strings. Backends must not parse
//     them. Middleware adapters may add prefixes, so the same key means
//     different records in different adapters.
//   - TTL: a positive TTL expires the key after that duration. A zero TTL
//     stores the value without expiry. Implementations may round up to their
//     time resolution, but a positive TTL must never become "no expiry".
//     Negative TTLs are invalid; adapters do not pass them.
//   - Lifecycle: the caller that created the backend owns it and calls Close
//     once, after in-flight operations. Other methods must not be called after
//     Close. Middleware adapters forward Close but never call it themselves.
//
// Example user implementation:
//
//	type MyRedisStorage struct { client *redis.Client }
//	func (s *MyRedisStorage) Get(ctx context.Context, key string) ([]byte, bool, error) { ... }
//	func (s *MyRedisStorage) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error { ... }
//	func (s *MyRedisStorage) Delete(ctx context.Context, key string) error { ... }
//
// Middlewares provide adapter types that wrap storage.Storage and handle
// serialization of their specific Record types.
//
// # Record adapters
//
// Middleware that stores serialized records, such as cache and idempotency,
// expose a [RecordStore] of their record type. [TypedStore] implements that
// interface by prefixing keys and serializing values with a [Codec], defaulting
// to [JSONCodec]. [AdapterConfig] holds the shared adapter settings; each
// middleware applies its own default key prefix.
//
// Adapter constructors return (Store, error) so a missing capability or a nil
// backend is reported before the first request. They never close the backend:
// the caller that created the backend owns its lifecycle.
//
// Backends that support distributed locking also implement Locker. Locker is a
// lease contract: Lock returns an opaque [LockToken], and Unlock releases the
// lock only when given that token. Implementations should store the token with
// the lock and release it with compare-and-delete, so an expired lease cannot
// be released by its previous holder after another caller acquires it.
// Lock and Unlock must be safe for concurrent use, and Lock must be atomic: at
// most one caller acquires a key at a time.
//
// Inspector implementations return the remaining TTL for an existing key with
// an expiry, and zero for a missing key or one without an expiry.
package storage
