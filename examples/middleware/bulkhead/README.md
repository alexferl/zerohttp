# Bulkhead Example

This example demonstrates fixed concurrency limiting with zerohttp.

A bulkhead caps how many requests may use a resource at the same time. Requests above the limit either wait in a bounded queue or are rejected, which protects connection pools and slow upstreams from being stampeded.

## Configuration

```go
app.Use(bulkhead.New(bulkhead.Config{
    Limit:         2,
    QueueSize:     4,
    WaitTimeout:   200 * time.Millisecond,
    ExcludedPaths: []string{"/unlimited"},
}))
```

- `Limit: 2` allows two concurrent requests.
- `QueueSize: 4` allows four more requests to wait for a slot.
- `WaitTimeout: 200ms` bounds how long a queued request waits.
- Requests beyond the queue are rejected with `503 Service Unavailable`, a Problem Details body, and a `Retry-After` header.

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

| Endpoint      | Description                                        |
|---------------|----------------------------------------------------|
| `GET /quick`  | Occupies a slot for 100ms                          |
| `GET /slow`   | Occupies a slot for 2s, enough to saturate          |
| `GET /unlimited` | Excluded from the bulkhead                      |

## Test Commands

### A single request is admitted
```bash
curl -i http://localhost:8080/quick
```

### Saturate the bulkhead
```bash
for i in $(seq 1 10); do
  curl -s -o /dev/null -w "%{http_code}\n" http://localhost:8080/slow &
done
wait
# Some requests return 200, the rest return 503.
# Queued requests time out after 200ms because /slow holds its slot for 2s.
```

### Inspect a rejection
```bash
curl -i http://localhost:8080/slow
# While the bulkhead is saturated:
# HTTP/1.1 503 Service Unavailable
# Retry-After: 1
# {"type":"about:blank","title":"Service Unavailable",...}
```

### Excluded path always runs
```bash
curl -i http://localhost:8080/unlimited
# Returns 200 even while the bulkhead is saturated.
```
