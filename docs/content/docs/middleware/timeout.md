---
title: Timeout
weight: 340
---

Request timeout middleware.

## Usage

```go
// 30 second timeout (default)
app.Use(timeout.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Duration` | 30 seconds | Duration for the request. |
| `StatusCode` | 504 (Gateway Timeout) | StatusCode to return on timeout. |
| `Message` | "" (empty) | Message to write on timeout. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip timeout enforcement. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where timeout is explicitly applied. If set, timeout will only be enforced for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, timeout applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
