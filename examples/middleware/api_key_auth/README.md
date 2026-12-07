# API Key Auth Example

This example demonstrates API key authentication with zerohttp.

## Features

- Constant-time API key comparison
- Key rotation aliases: two secrets can share one key ID
- Scopes exposed through the authenticated identity
- Cache bypass for requests carrying `X-API-Key`

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Keys

| Key             | ID       | Scopes      |
|-----------------|----------|-------------|
| `demo-key`      | `demo`   | read, write |
| `demo-key-old`  | `demo`   | read, write |
| `read-only-key` | `reader` | read        |

The two `demo` keys are rotation aliases. Both authenticate as `demo`.

## Endpoints

| Endpoint      | Description                                                      |
|---------------|------------------------------------------------------------------|
| `GET /public` | Cacheable public response; bypassed when `X-API-Key` is present  |
| `GET /me`     | Returns the authenticated key ID and scopes                      |
| `GET /admin`  | Requires the `write` scope                                       |

## Test Commands

### Public response is cached
```bash
curl -i http://localhost:8080/public
curl -i http://localhost:8080/public
# The first response has Cache-Status: fwd=miss
# The second has Cache-Status: hit
```

### API-key requests bypass the cache
```bash
curl -i -H 'X-API-Key: demo-key' http://localhost:8080/public
# Cache-Status: fwd=bypass
```

### Authenticate with either rotation alias
```bash
curl -i -H 'X-API-Key: demo-key' http://localhost:8080/me
curl -i -H 'X-API-Key: demo-key-old' http://localhost:8080/me
# Both return {"key_id":"demo",...}
```

### Scope check
```bash
curl -i -H 'X-API-Key: demo-key' http://localhost:8080/admin
curl -i -H 'X-API-Key: read-only-key' http://localhost:8080/admin
# The second request returns 403
```

### Missing or invalid key
```bash
curl -i http://localhost:8080/me
curl -i -H 'X-API-Key: wrong' http://localhost:8080/me
# Both return 401
```
