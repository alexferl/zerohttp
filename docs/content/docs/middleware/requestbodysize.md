---
title: Request Body Size
weight: 270
---

Request body size limiting middleware.

## Usage

```go
// Limit to 1MB (default)
app.Use(requestbodysize.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `MaxBytes` | 1MB | MaxBytes is the maximum request body size in bytes. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip body size limiting. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where body size limiting is explicitly applied. If set, body size limiting will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, body size limiting applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
