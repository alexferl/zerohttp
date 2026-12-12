---
title: Prefer
weight: 230
---

[RFC 7240](https://www.rfc-editor.org/rfc/rfc7240.html) Prefer header parsing.

## Usage

```go
app.Use(prefer.New())
```

## Parsing

`prefer.Parse` and `prefer.FromRequest` populate `Preferences` with the valid
known preferences. Unrecognized preferences are preserved in `Unknown`, and
known preferences with malformed values are preserved in `Invalid`; neither is
ever written to `Preference-Applied`.

`Preferences.Applied` and `prefer.Apply` take the preferences the handler
actually honored. Calling `Applied` with no names returns an empty string, so a
response never claims a preference the server did not apply.

```go
p, _ := prefer.FromContext(r.Context())
if p.Return == prefer.ReturnMinimal {
    prefer.Apply(w, p, prefer.Return)
    w.WriteHeader(http.StatusNoContent)
    return nil
}
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip parsing. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where parsing is explicitly applied. If set, the Prefer header is only parsed for paths matching these patterns. Cannot be used with ExcludedPaths - setting both will panic. |
| `ExcludedFunc` | - | ExcludedFunc is a custom function to determine if parsing should be skipped for a request. |
