---
title: Prefer
weight: 230
---

[RFC 7240](https://www.rfc-editor.org/rfc/rfc7240.html) Prefer header parsing.

## Usage

```go
app.Use(prefer.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip parsing. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where parsing is explicitly applied. If set, the Prefer header is only parsed for paths matching these patterns. Cannot be used with ExcludedPaths - setting both will panic. |
| `ExcludedFunc` | - | ExcludedFunc is a custom function to determine if parsing should be skipped for a request. |
