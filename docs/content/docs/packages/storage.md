---
title: Storage
weight: 110
---

`storage` defines one low-level key-value interface that middleware backends share. Implement it once for Redis, PostgreSQL, or another store, then wrap it for each middleware that needs persistence.

## Interface

```go
type Storage interface {
    Get(ctx context.Context, key string) ([]byte, bool, error)
    Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
    Delete(ctx context.Context, key string) error
    Close() error
}
```

`Get` returns `nil, false, nil` when the key does not exist. `Set` must honor the TTL. Keys are opaque strings; middleware adapters add their own prefixes.

## Contract

Implementations must follow these rules:

- **Concurrency**: one backend is safe for concurrent use by multiple goroutines and may be shared by several middleware and handlers.
- **Values**: `Set` copies the value before retaining it, and `Get` returns bytes the caller may modify without changing the stored value. In-memory backends must copy on both paths.
- **Keys**: keys are opaque, case-sensitive strings. Backends must not parse them. Adapters add prefixes, so the same key can mean different records in different adapters.
- **TTL**: a positive TTL expires the key after that duration; zero stores it without expiry. A backend may round up to its time resolution, but a positive TTL must never become "no expiry". Negative TTLs are invalid and adapters do not pass them.
- **Lifecycle**: the caller that created the backend owns it and calls `Close` once, after in-flight operations. Other methods must not be called after `Close`. Middleware adapters forward `Close` but never call it themselves.

`Locker` adds the lease rules described below. `Lock` must be atomic and, like `Unlock`, safe for concurrent use. `Inspector.TTL` returns the remaining TTL for an existing key with an expiry, and zero for a missing key or one without an expiry.

## Conformance suite

[`storage/storagetest`](https://pkg.go.dev/go.zerohttp.dev/zerohttp/v2/storage/storagetest) provides the conformance checks for each layer:

```go
func TestStorage(t *testing.T) {
    storagetest.RunAll(t, func(t *testing.T) storage.Storage {
        return NewRedisStorage(...)
    })
}
```

`RunAll` requires `Storage`, `Locker`, and `Inspector`. Backends with only the base interface call `Run`; the optional layers have `RunLocker` and `RunInspector`. Each subtest gets a fresh instance from the factory and closes it at the end.

Backends with a simulated clock, such as a miniredis test server, can implement the `storagetest.Advance` interface on a wrapper. The suite then moves the clock instead of waiting in real time:

```go
type testStore struct {
    *RedisStorage
    server *miniredis.Miniredis
}

func (s *testStore) Advance(d time.Duration) { s.server.FastForward(d) }
```

## Optional capabilities

Two optional interfaces extend the base contract:

```go
type Locker interface {
    Lock(ctx context.Context, key string, ttl time.Duration) (LockToken, bool, error)
    Unlock(ctx context.Context, key string, token LockToken) error
}

type LockToken string
```

`Locker` is required by the idempotency middleware. A lock is a lease: `Lock`
returns an opaque `LockToken` that identifies the holder, and `Unlock` releases
the lock only when called with that token. The zero token means the lock was not
acquired.

Implementations must use compare-and-delete: store the token with the lock,
and on `Unlock` read the stored token and delete the key only when it matches
the presented token. When the lease expired and another holder acquired the
lock, `Unlock` must return `storage.ErrLockNotHeld` and leave the new lock in
place. A plain `DELETE` would release a lock owned by someone else.

```go
type Inspector interface {
    TTL(ctx context.Context, key string) (time.Duration, error)
}
```

`Inspector` exposes remaining TTL for custom middleware. The cache middleware tracks freshness inside its stored record, so it does not require `Inspector`.

## Example implementation

```go
type RedisStorage struct {
    client *redis.Client
}

func (s *RedisStorage) Get(ctx context.Context, key string) ([]byte, bool, error) {
    val, err := s.client.Get(ctx, key).Bytes()
    if errors.Is(err, redis.Nil) {
        return nil, false, nil
    }
    return val, err == nil, err
}

func (s *RedisStorage) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
    return s.client.Set(ctx, key, val, ttl).Err()
}

func (s *RedisStorage) Delete(ctx context.Context, key string) error {
    return s.client.Del(ctx, key).Err()
}

func (s *RedisStorage) Close() error {
    return s.client.Close()
}

// Lock stores a unique token with the lock and returns it to the caller.
func (s *RedisStorage) Lock(ctx context.Context, key string, ttl time.Duration) (storage.LockToken, bool, error) {
    token := storage.LockToken(newLockToken())
    acquired, err := s.client.SetArgs(ctx, key, string(token), redis.SetArgs{
        Mode: "NX",
        TTL:  ttl,
    }).Result()
    if err != nil {
        return "", false, err
    }
    return token, acquired != "", nil
}

var releaseLock = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
    return redis.call("DEL", KEYS[1])
end
return 0
`)

// Unlock deletes the lock only when the stored token matches.
func (s *RedisStorage) Unlock(ctx context.Context, key string, token storage.LockToken) error {
    released, err := releaseLock.Run(ctx, s.client, []string{key}, string(token)).Int64()
    if err != nil {
        return err
    }
    if released == 0 {
        return storage.ErrLockNotHeld
    }
    return nil
}
```

`newLockToken` must return a cryptographically random string that is unique
across clients, for example 16 random bytes encoded as hex.

## Middleware adapters

Each middleware serializes its own record type on top of `storage.Storage`:

| Middleware | Adapter | Requires |
|---|---|---|
| `cache` | `cache.NewStorageAdapter(store)` | `Storage` |
| `idempotency` | `idempotency.NewStorageAdapter(store)` | `Storage` and `Locker` |
| `jwtauth` | `jwtauth.NewStorageAdapter(store)` | `Storage` |

Every adapter constructor returns `(Store, error)`. Check the error before
using the adapter.

```go
store := NewRedisStorage(client)

app := zh.New()
cacheStore, err := cache.NewStorageAdapter(store)
if err != nil {
    log.Fatal(err)
}
app.Use(cache.New(cache.Config{
    Store: cacheStore,
}))
```

The `zerohttp-contrib` repository includes a production
[Redis implementation](https://zerohttp-dev.github.io/contrib/docs/storage/)
of `storage.Storage` and `storage.Locker`.

## API reference

[`storage` on pkg.go.dev](https://pkg.go.dev/go.zerohttp.dev/zerohttp/v2/storage)
