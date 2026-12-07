---
title: Content Charset
weight: 70
---

Content-Type charset validation middleware for [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) representation metadata.

## Usage

```go
// Accept only UTF-8
app.Use(contentcharset.New(contentcharset.Config{
    AllowedCharsets: []string{"utf-8"},
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Charsets` | ["utf-8", ""] | Charsets is a list of allowed character encodings. An empty string allows requests with no charset specified. |
