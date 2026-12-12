package storage

import (
	"context"
	"errors"
	"time"
)

// ErrLockNotSupported is returned by NewStorageAdapter when the provided
// storage backend does not implement storage.Locker.
var ErrLockNotSupported = errors.New("storage: locking not supported by backend")

// ErrNilStorage is returned by adapter constructors when the storage backend
// is nil.
var ErrNilStorage = errors.New("storage: nil storage backend")

// ErrLockNotHeld is returned by Locker.Unlock when the lease token does not
// match the current holder. This happens when the lease expired and another
// caller acquired the lock, or when the caller passes a token it did not
// receive from Lock. The lock is not released in that case.
var ErrLockNotHeld = errors.New("storage: lock not held by token")

// LockToken identifies a lock lease returned by Locker.Lock.
//
// Tokens are opaque: callers must pass the token they received back to
// Locker.Unlock and must not parse or construct one. The zero value is
// reserved for "lock not acquired".
type LockToken string

// Closer is the lifecycle contract shared by storage backends and the
// middleware stores that wrap them. The caller that created the resource owns
// it and calls Close once, after in-flight operations. Middleware never calls
// Close on a store it did not create.
type Closer interface {
	// Close releases resources associated with the resource.
	// Returns an error if the close operation fails.
	//
	// The caller that created the resource calls Close once, after in-flight
	// operations. No other method may be called afterwards.
	Close() error
}

// Storage is the low-level key-value interface for storage backends.
// Users implement this interface to provide their own storage (Redis, PostgreSQL, etc.)
//
// Implementations must be safe for concurrent use by multiple goroutines and
// follow the copying, key, TTL, and lifecycle rules documented in the package.
type Storage interface {
	// Get retrieves a value by key.
	// Returns the value, true if found, and any error.
	// If not found, returns nil, false, nil error.
	//
	// The returned slice belongs to the caller: modifying it must not change
	// the stored value.
	Get(ctx context.Context, key string) ([]byte, bool, error)

	// Set stores a value with the given TTL.
	// A positive TTL expires the key after that duration; zero stores it
	// without expiry.
	// Returns an error if the operation fails.
	//
	// Set must copy val before retaining it.
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error

	// Delete removes a key from storage.
	// Returns an error if the operation fails.
	Delete(ctx context.Context, key string) error

	Closer
}

// Locker is an optional interface for Storage implementations that support
// distributed locking (required by idempotency middleware).
//
// A lock is a lease. Lock returns a token that identifies the acquisition, and
// Unlock releases the lease only when called with that token. The TTL bounds
// the lease, so a crashed or stalled holder cannot deadlock the key. Because
// the lease can expire while the original holder is still running, Unlock must
// use compare-and-delete: read the stored token, compare it with the presented
// token, and delete the key only when they match. A plain DELETE is not safe,
// since it would release a lock that another caller now holds.
//
// Lock and Unlock must be safe for concurrent use. Lock must be atomic, so at
// most one caller acquires a key at a time. Both methods must work even when
// the caller uses a different process or storage client than the one that
// acquired the lease.
type Locker interface {
	// Lock acquires an exclusive lease for the given key with the specified
	// TTL. The TTL ensures the lock auto-expires if the caller crashes between
	// Lock and Unlock, preventing permanent deadlocks.
	//
	// It returns a non-empty token and true when the lock was acquired. It
	// returns an empty token and false when the lock is already held. The
	// returned token must be passed to Unlock to release the lease.
	Lock(ctx context.Context, key string, ttl time.Duration) (LockToken, bool, error)

	// Unlock releases the lease for the given key only if token matches the
	// current holder. Implementations must leave the lock untouched and return
	// ErrLockNotHeld when the token is stale, for example after the TTL expired
	// and another caller acquired the lock.
	Unlock(ctx context.Context, key string, token LockToken) error
}

// Inspector is an optional interface for Storage implementations that support
// TTL introspection. The cache middleware tracks freshness in the stored
// record instead, so Inspector is not required for stale-while-revalidate.
// It is available for custom middleware that needs TTL information.
type Inspector interface {
	// TTL returns the remaining time-to-live for a key.
	// Returns 0 if the key does not exist or has no TTL.
	TTL(ctx context.Context, key string) (time.Duration, error)
}
