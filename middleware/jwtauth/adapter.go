package jwtauth

import (
	"context"
	"errors"
	"fmt"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/storage"
)

// ErrAtomicConsumeNotSupported is returned when a storage backend cannot
// provide an atomic check-and-revoke operation. It wraps
// storage.ErrLockNotSupported.
var ErrAtomicConsumeNotSupported = fmt.Errorf("jwtauth: %w", storage.ErrLockNotSupported)

// ErrConsumeInProgress is returned when another caller currently holds the
// consume lock for a token.
var ErrConsumeInProgress = errors.New("jwtauth: token consume already in progress")

// consumeLockTTL bounds how long a consume lock can be held. It is intentionally
// much shorter than a token lifetime so a crashed caller cannot block a jti
// until the token expires.
const (
	consumeLockTTL       = 10 * time.Second
	consumeTimeout       = 5 * time.Second
	consumeUnlockTimeout = 2 * time.Second
)

// StorageAdapter wraps a storage.Storage to implement RevocationStore.
// This allows jwtauth to use any storage.Storage backend for token revocation.
type StorageAdapter struct {
	storage   storage.Storage
	keyPrefix string
}

// StorageAdapterConfig configures the StorageAdapter.
type StorageAdapterConfig struct {
	// KeyPrefix is the prefix for revocation keys.
	// Default: "jwt:revoke:"
	KeyPrefix string
}

// DefaultStorageAdapterConfig returns the default configuration for StorageAdapter.
func DefaultStorageAdapterConfig() StorageAdapterConfig {
	return StorageAdapterConfig{
		KeyPrefix: "jwt:revoke:",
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
	return d
}

// NewStorageAdapter creates a RevocationStore from a storage.Storage.
// This allows sharing the same storage backend between idempotency, cache, and jwtauth.
// It returns [storage.ErrNilStorage] when s is nil.
//
// Use NewConsumingStorageAdapter when the backend implements storage.Locker
// and a Store needs atomic Consume for single-use refresh rotation.
//
// Example:
//
//	redisStorage := storage.NewRedisStorage(redisClient, storage.RedisStorageConfig{
//	    KeyPrefix: "app:",
//	})
//	revocationStore, err := jwtauth.NewStorageAdapter(redisStorage)
//
//	// Use the adapter from a Store implementation that calls Revoke and
//	// IsRevoked with the token's JTI and its remaining lifetime.
//	type myStore struct {
//	    jwtauth.RevocationStore
//	    // ... validation and generation fields
//	}
func NewStorageAdapter(s storage.Storage, cfg ...StorageAdapterConfig) (RevocationStore, error) {
	if s == nil {
		return nil, storage.ErrNilStorage
	}
	return newStorageAdapter(s, cfg...), nil
}

func newStorageAdapter(s storage.Storage, cfg ...StorageAdapterConfig) *StorageAdapter {
	c := DefaultStorageAdapterConfig()
	if user, ok := zconfig.SingleConfig("jwtauth.NewStorageAdapter", cfg); ok {
		c = user.withDefaults()
	}

	return &StorageAdapter{
		storage:   s,
		keyPrefix: c.KeyPrefix,
	}
}

// NewConsumingStorageAdapter creates a ConsumingRevocationStore from a
// storage.Storage that implements storage.Locker. It returns
// ErrAtomicConsumeNotSupported when the backend cannot lock atomically.
func NewConsumingStorageAdapter(s storage.Storage, cfg ...StorageAdapterConfig) (ConsumingRevocationStore, error) {
	if _, ok := s.(storage.Locker); !ok {
		return nil, ErrAtomicConsumeNotSupported
	}
	return newStorageAdapter(s, cfg...), nil
}

func (a *StorageAdapter) revokeKey(jti string) string {
	return a.keyPrefix + jti
}

// Revoke stores a revocation marker for the given JTI with the specified TTL.
// The marker value is a simple "1" to minimize storage.
func (a *StorageAdapter) Revoke(ctx context.Context, jti string, ttl time.Duration) error {
	if jti == "" {
		return nil
	}
	return a.storage.Set(ctx, a.revokeKey(jti), []byte("1"), ttl)
}

// IsRevoked checks if a revocation marker exists for the given JTI.
func (a *StorageAdapter) IsRevoked(ctx context.Context, jti string) (bool, error) {
	if jti == "" {
		return false, nil
	}
	_, found, err := a.storage.Get(ctx, a.revokeKey(jti))
	if err != nil {
		return false, fmt.Errorf("failed to check token revocation: %w", err)
	}
	return found, nil
}

// Consume atomically checks and revokes jti when the backing storage
// implements storage.Locker. It returns false when jti is already revoked,
// ErrTokenNotConsumable for an empty jti, and ErrConsumeInProgress when
// another caller holds the consume lock.
func (a *StorageAdapter) Consume(ctx context.Context, jti string, ttl time.Duration) (bool, error) {
	if jti == "" {
		return false, ErrTokenNotConsumable
	}

	locker, ok := a.storage.(storage.Locker)
	if !ok {
		return false, ErrAtomicConsumeNotSupported
	}

	// Detach from request cancellation so a disconnected client cannot leave
	// the consume lock held without completing the revocation.
	opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), consumeTimeout)
	defer cancel()

	lockKey := a.revokeKey(jti) + ":consume-lock"
	lockToken, acquired, err := locker.Lock(opCtx, lockKey, consumeLockTTL)
	if err != nil {
		return false, fmt.Errorf("lock token for consumption: %w", err)
	}
	if !acquired {
		return false, ErrConsumeInProgress
	}
	defer func() {
		unlockCtx, unlockCancel := context.WithTimeout(context.WithoutCancel(ctx), consumeUnlockTimeout)
		defer unlockCancel()
		_ = locker.Unlock(unlockCtx, lockKey, lockToken)
	}()

	revoked, err := a.IsRevoked(opCtx, jti)
	if err != nil {
		return false, err
	}
	if revoked {
		return false, nil
	}
	if err := a.Revoke(opCtx, jti, ttl); err != nil {
		return false, err
	}
	return true, nil
}

// Close releases resources associated with the underlying storage.
func (a *StorageAdapter) Close() error {
	return a.storage.Close()
}

// ConsumingStoreAdapter adds claims-based atomic consumption to a Store using
// a ConsumingRevocationStore. Validate, Generate, and Close come from the
// embedded Store; Revoke, IsRevoked, and Consume are delegated to the
// revocation store.
type ConsumingStoreAdapter struct {
	Store
	revocations ConsumingRevocationStore
}

// NewConsumingStoreAdapter combines a Store with an atomic revocation store.
func NewConsumingStoreAdapter(store Store, revocations ConsumingRevocationStore) *ConsumingStoreAdapter {
	return &ConsumingStoreAdapter{Store: store, revocations: revocations}
}

func (a *ConsumingStoreAdapter) jtiAndTTL(claims map[string]any) (string, time.Duration, bool) {
	jti := GetJTI(claims)
	exp := expirationFromClaims(claims)
	if jti == "" || exp.IsZero() {
		return "", 0, false
	}
	ttl := time.Until(exp)
	return jti, ttl, ttl > 0
}

// Revoke delegates to the revocation store.
func (a *ConsumingStoreAdapter) Revoke(ctx context.Context, claims map[string]any) error {
	jti, ttl, ok := a.jtiAndTTL(claims)
	if !ok {
		return nil
	}
	return a.revocations.Revoke(ctx, jti, ttl)
}

// IsRevoked delegates to the revocation store.
func (a *ConsumingStoreAdapter) IsRevoked(ctx context.Context, claims map[string]any) (bool, error) {
	jti, _, ok := a.jtiAndTTL(claims)
	if !ok {
		return false, nil
	}
	return a.revocations.IsRevoked(ctx, jti)
}

// Consume delegates to the revocation store. Claims without a jti or exp
// cannot enforce single-use and return ErrTokenNotConsumable.
func (a *ConsumingStoreAdapter) Consume(ctx context.Context, claims map[string]any) (bool, error) {
	jti := GetJTI(claims)
	exp := expirationFromClaims(claims)
	if jti == "" || exp.IsZero() {
		return false, ErrTokenNotConsumable
	}
	ttl := time.Until(exp)
	if ttl <= 0 {
		return false, nil
	}
	return a.revocations.Consume(ctx, jti, ttl)
}

// Close closes the revocation store and, when it exposes Close, the embedded
// Store. The two must not refer to the same underlying resource.
func (a *ConsumingStoreAdapter) Close() error {
	var errs []error
	if closer, ok := a.Store.(interface{ Close() error }); ok {
		if err := closer.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if err := a.revocations.Close(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

var (
	_ RevocationStore          = (*StorageAdapter)(nil)
	_ ConsumingRevocationStore = (*StorageAdapter)(nil)
	_ ConsumingStore           = (*ConsumingStoreAdapter)(nil)
)
