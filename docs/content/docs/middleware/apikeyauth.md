---
title: API Key Auth
weight: 10
---

API key authentication middleware.

## Usage

```go
app.Use(apikeyauth.New(apikeyauth.Config{
    Keys: []apikeyauth.Key{
        {ID: "service-a", Secret: os.Getenv("API_KEY"), Scopes: []string{"read"}},
    },
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Keys` | - | Keys is the static set of accepted API keys. Exactly one of Keys or Lookup must be set. Secrets are hashed in memory and compared in constant time against every configured key. |
| `Lookup` | - | Lookup resolves a presented key dynamically. Exactly one of Keys or Lookup must be set. Lookup must compare secrets in constant time and must fail closed on errors. |
| `Extractor` | - | Extractor returns the presented key. When set, HeaderName and QueryParam are ignored. |
| `HeaderName` | "X-API-Key" | HeaderName is the request header containing the key. |
| `QueryParam` | "" | QueryParam, when non-empty, allows the key to be supplied as a query parameter. Query strings leak through logs, proxies, and browser history, so this is disabled by default. The header takes precedence when both are present. Exclude these paths from the cache: the key becomes part of the URL and therefore the cache key. |
| `ErrorHandler` | 401 for missing or invalid keys, 500 for lookup failures. | ErrorHandler is called when authentication fails. The failure is available through [GetError]. |
| `OnSuccess` | - | OnSuccess is called after a key is accepted. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip API key authentication. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where API key authentication is explicitly applied. If set, authentication will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, authentication applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
