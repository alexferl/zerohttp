---
title: CORS
weight: 100
---

Cross-Origin Resource Sharing middleware, as defined by the [WHATWG Fetch Standard](https://fetch.spec.whatwg.org/).

## Usage

```go
// Allow all origins (development only)
app.Use(cors.New(cors.DefaultConfig))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `AllowedOrigins` | ["*"] | AllowedOrigins is a list of allowed origins. Use ["*"] to allow all origins. |
| `AllowedMethods` | [GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS] | AllowedMethods is a list of allowed HTTP methods. |
| `AllowedHeaders` | [Accept, Authorization, Content-Type, X-CSRF-Token, X-Request-Id] | AllowedHeaders is a list of allowed request headers. |
| `ExposedHeaders` | [] | ExposedHeaders is a list of headers exposed to the client. |
| `AllowCredentials` | false | AllowCredentials indicates whether credentials are allowed. |
| `MaxAge` | 86400 (24 hours) | MaxAge indicates how long preflight requests can be cached (in seconds). Set to 0 to disable preflight caching. Use a pointer to distinguish between "not set" and an explicit 0. |
| `OptionsPassthrough` | false | OptionsPassthrough allows OPTIONS requests to be passed to the next handler. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip CORS processing. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where CORS processing is explicitly applied. If set, CORS will only be processed for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, CORS applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
| `AllowOriginFunc` | - | AllowOriginFunc is a custom function to validate origins dynamically. If set, this takes precedence over AllowedOrigins matching. |
