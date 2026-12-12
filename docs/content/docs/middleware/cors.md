---
title: CORS
weight: 100
---

Cross-Origin Resource Sharing middleware, as defined by the [WHATWG Fetch Standard](https://fetch.spec.whatwg.org/).

## Usage

```go
// Allow all origins (development only)
app.Use(cors.New(cors.DefaultConfig()))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `AllowedOrigins` | ["*"] | AllowedOrigins is a list of allowed origins. Use ["*"] to allow all origins. Matching lowercases the scheme and host, drops a default HTTP or HTTPS port, and accepts a trailing slash. Invalid origins panic at construction. Wildcard origins cannot be combined with `AllowCredentials` unless `AllowOriginFunc` is set; doing so panics. |
| `AllowedMethods` | [GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS] | AllowedMethods is a list of allowed HTTP methods. Use ["*"] to allow any method. Wildcard preflight responses echo the requested method. |
| `AllowedHeaders` | [Accept, Authorization, Content-Type, X-CSRF-Token, X-Request-Id] | AllowedHeaders is a list of allowed request headers. Use ["*"] to allow any header. Wildcard preflight responses echo the requested headers. |
| `ExposedHeaders` | [] | ExposedHeaders is a list of headers exposed to the client. |
| `AllowCredentials` | false | AllowCredentials indicates whether credentials are allowed. Requires an explicit `AllowedOrigins` list or `AllowOriginFunc`; a wildcard list without a func panics. |
| `MaxAge` | 86400 (24 hours) | MaxAge indicates how long preflight requests can be cached (in seconds). Set to 0 to disable preflight caching. Use a pointer to distinguish between "not set" and an explicit 0. |
| `OptionsPassthrough` | false | OptionsPassthrough allows preflight OPTIONS requests, which have an Origin header, to be passed to the next handler after the CORS headers are set. OPTIONS requests without an Origin are not CORS requests and always pass through. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip CORS processing. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where CORS processing is explicitly applied. If set, CORS will only be processed for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, CORS applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
| `AllowOriginFunc` | - | AllowOriginFunc is a custom function to validate origins dynamically. If set, this takes precedence over AllowedOrigins matching. |

## Dynamic origins

When `AllowOriginFunc` parses the Origin, compare the parsed scheme and host
against an allowlist. Do not use a bare suffix check: a check such as
`strings.HasSuffix(origin, "example.com")` also accepts
`https://example.com.evil.test`. Parsing with `net/url` and comparing
`u.Host` avoids that mistake.

## Caching

Responses that reflect an origin carry `Vary: Origin`. Preflight responses
also carry `Vary: Access-Control-Request-Method` and
`Vary: Access-Control-Request-Headers`, because the allowed methods and
headers depend on the request. Wildcard method and header configurations echo
the requested values in the preflight response, which keeps the response valid
when credentials are used.
