# API Versioning Example

Demonstrates path, header, and media type API version negotiation.

The versioning middleware runs before routing, so it is installed through
`zerohttp.Config.ServerMiddleware`. Routes are registered in version groups,
which prefix them with the version name.

## Features

- Path negotiation: `/v1/users` and `/v2/users`
- Header negotiation: `API-Version: v2`
- Vendor media type negotiation: `Accept: application/vnd.example.v2+json`
- Deprecation and Sunset headers for `v1`
- `successor-version` links
- Retired versions returning `410 Gone`
- Unversioned infrastructure endpoints via `ExcludedPaths`
- Public paths preserved in logs and Redirect `Location` headers

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Test Commands

### Unversioned endpoint

`/health` is excluded from version negotiation, so it works without a version:

```bash
curl http://localhost:8080/health
```

### Current version (path)

```bash
curl http://localhost:8080/v2/users
```

### Current version (header)

A request without a version uses `v2`. The header can select it explicitly:

```bash
curl -H "API-Version: v2" http://localhost:8080/users
```

### Deprecated version (header)

The response includes `Deprecation`, `Sunset`, and `Link` headers. Use `-i` to
see them:

```bash
curl -i -H "API-Version: v1" http://localhost:8080/users
```

### Deprecation headers on unmatched responses

The headers cover every response for the version, not just successful route
matches. Auto-generated `OPTIONS` and `405` responses carry them too:

```bash
curl -i -X OPTIONS http://localhost:8080/v1/users
curl -i -X DELETE http://localhost:8080/v1/users
```

### Deprecated version (media type)

When the version is selected from `Accept`, the response uses the negotiated
vendor media type:

```bash
curl -i -H "Accept: application/vnd.example.v1+json" http://localhost:8080/users
```

### Retired version

`v3` is retired and returns `410 Gone`:

```bash
curl -i http://localhost:8080/v3/users
```

### Unsupported version

An unknown version is rejected with `400 Bad Request`:

```bash
curl -i -H "API-Version: v99" http://localhost:8080/users
```

## How It Works

The middleware selects a version in this order:

1. The path, when it starts with a registered version (`/v2/...`)
2. The `API-Version` header
3. The vendor media type in `Accept`
4. The configured current version (`v2`)

Before routing, the middleware rewrites the public path (`/users`) to the
versioned path (`/v2/users`). `versioning.OriginalPath(r)` returns the path
the client requested, and middleware such as the request logger and HMAC
signing uses it automatically.

Paths in `ExcludedPaths` bypass negotiation entirely, so they are passed to the
router unchanged. Supports exact matches (`/health`), prefixes (`/metrics/`),
and wildcard suffixes (`/metrics*`).
