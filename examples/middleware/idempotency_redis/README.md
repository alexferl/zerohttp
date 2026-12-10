# Idempotency Middleware with Redis Example

This example demonstrates idempotent request handling using Redis as the storage backend. This ensures safe retries for state-changing operations across multiple server instances.

## Features

- Redis-backed idempotency storage
- Distributed locking to prevent concurrent request processing
- Automatic deduplication of requests with the same idempotency key
- Configurable TTL for cached responses
- Per-route idempotency configuration

## Prerequisites

### Start Redis with Docker

```bash
# Start Redis container
docker run -d --name redis -p 6379:6379 redis:7-alpine

# Verify Redis is running
docker ps

# View Redis logs
docker logs redis
```

### Or use Docker Compose

```yaml
version: '3.8'
services:
  redis:
    image: redis:7-alpine
    ports:
      - "6379:6379"
```

```bash
docker-compose up -d
```

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

| Endpoint             | Idempotency | Description                         |
|----------------------|-------------|-------------------------------------|
| `POST /api/payments` | Yes         | Payment processing with idempotency |
| `POST /api/regular`  | No          | Regular endpoint (for comparison)   |

## Test Commands

### 1. Idempotent payment request

```bash
curl -X POST http://localhost:8080/api/payments \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: payment-123' \
  -d '{"amount":100.00,"currency":"USD","to":"merchant123"}'
```

Response:
```json
{
  "id": "pay_1704067200",
  "amount": 100.00,
  "currency": "USD",
  "to": "merchant123",
  "status": "completed"
}
```

### 2. Send the same request again (deduplication)

```bash
curl -X POST http://localhost:8080/api/payments \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: payment-123' \
  -d '{"amount":100.00,"currency":"USD","to":"merchant123"}'
```

Notice the response is identical (same `id`) - the request was deduplicated and the cached response was returned without re-processing the payment.

### 3. Different idempotency key (new request)

```bash
curl -X POST http://localhost:8080/api/payments \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: payment-456' \
  -d '{"amount":200.00,"currency":"USD","to":"merchant456"}'
```

This creates a new payment with a different `id`.

### 4. Regular endpoint (no idempotency)

```bash
curl -X POST http://localhost:8080/api/regular
```

Each request returns a different timestamp (not idempotent).

### 5. Inspect Redis directly

```bash
# List all idempotency keys (key format is idempotencyKey:Method:Path:BodyHash)
redis-cli keys 'zerohttp:idempotency:*'

# Get a specific cached response (use the full key from the keys command)
redis-cli get 'zerohttp:idempotency:payment-123:POST:/api/payments:HASH'

# Check for active locks (should be empty unless processing)
redis-cli keys 'zerohttp:idempotency:*:lock'
```

## Implementation Details

The `RedisIdempotencyStore` implements the `idempotency.Store` interface:

```go
type Store interface {
    Get(ctx context.Context, key string) (Record, bool, error)
    Set(ctx context.Context, key string, record Record, ttl time.Duration) error
    Lock(ctx context.Context, key string) (storage.LockToken, bool, error)
    Unlock(ctx context.Context, key string, token storage.LockToken) error
    Close() error
}
```

- **Get**: Retrieves cached responses from Redis
- **Set**: Stores responses with TTL for automatic expiration
- **Lock/Unlock**: Distributed leases using Redis `SET NX` to prevent concurrent
  processing. `Lock` stores a random token as the lock value. `Unlock` runs a
  compare-and-delete script that removes the key only when the token still
  matches, so a holder whose TTL expired cannot release a lock that another
  request acquired.
- Records are JSON-serialized before storage

**Key Format**: The idempotency key combines the header value, HTTP method, request path, and body hash:
`{prefix}:{idempotencyKey}:{Method}:{Path}:{BodyHash}`
This ensures that requests with the same idempotency key but different bodies are treated as separate operations.

## Cleanup

```bash
# Stop and remove Redis container
docker stop redis
docker rm redis
```
