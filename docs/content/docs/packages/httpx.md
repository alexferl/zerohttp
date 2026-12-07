---
title: HTTP Constants
weight: 40
---

`httpx` collects HTTP header names, content types, authentication schemes, cache directives, and other common values as constants. Using the constants avoids typos and keeps casing consistent across handlers and middleware.

## Usage

```go
w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
w.Header().Set(httpx.HeaderCacheControl, httpx.CacheControlNoStore)
w.Header().Set(httpx.HeaderXRequestId, requestID)
```

```go
if r.Header.Get(httpx.HeaderAuthorization) == "" {
    // ...
}
```

## What is included

| Group | Examples |
|---|---|
| MIME types | `MIMEApplicationJSON`, `MIMEApplicationProblemJSON`, `MIMETextEventStream`, `MIMETextHTML` |
| Request headers | `HeaderAccept`, `HeaderAuthorization`, `HeaderContentType`, `HeaderIfNoneMatch` |
| Response headers | `HeaderCacheControl`, `HeaderETag`, `HeaderLocation`, `HeaderVary` |
| CORS headers | `HeaderAccessControlAllowOrigin`, `HeaderAccessControlAllowMethods` |
| Security headers | `HeaderContentSecurityPolicy`, `HeaderStrictTransportSecurity` |
| Authentication | `AuthSchemeBasic`, `AuthSchemeBearer` |
| Cache values | `CacheControlNoStore`, `CacheControlNoCache`, `CacheControlPublic` |
| Connection values | `ConnectionClose`, `ConnectionKeepAlive`, `UpgradeWebSocket` |

The package is data only: no functions, no state. The complete list is on pkg.go.dev.

## API reference

[`httpx` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/httpx)
