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

## Optional capabilities

Two optional interfaces extend the base contract:

```go
type Locker interface {
    Lock(ctx context.Context, key string, ttl time.Duration) (bool, error)
    Unlock(ctx context.Context, key string) error
}
```

`Locker` is required by the idempotency middleware. `Unlock` should verify ownership, for example with a token stored at `Lock` time, so an expired lock held by another process is not released by mistake.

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
```

## Middleware adapters

Each middleware serializes its own record type on top of `storage.Storage`:

| Middleware | Adapter | Requires |
|---|---|---|
| `cache` | `cache.NewStorageAdapter(store)` | `Storage` |
| `idempotency` | `idempotency.NewStorageAdapter(store)` | `Storage` and `Locker` |
| `jwtauth` | `jwtauth.NewStorageAdapter(store)` | `Storage` |

```go
store := NewRedisStorage(client)

app := zh.New()
app.Use(cache.New(cache.Config{
    Store: cache.NewStorageAdapter(store),
}))
```

The `zerohttp-contrib` repository includes a production
[Redis implementation](https://alexferl.github.io/zerohttp-contrib/docs/storage/)
of `storage.Storage` and `storage.Locker`.

## API reference

[`storage` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/storage)
