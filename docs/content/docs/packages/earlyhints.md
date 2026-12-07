---
title: Early Hints
weight: 10
---

`earlyhints` sends HTTP 103 Early Hints ([RFC 8297](https://www.rfc-editor.org/rfc/rfc8297.html)), letting clients start fetching resources while the final response is still being built. Browsers use `Link` headers with `rel="preload"` to fetch assets early.

## Usage

Send raw `Link` header values:

```go
import "github.com/alexferl/zerohttp/earlyhints"

func handler(w http.ResponseWriter, r *http.Request) error {
    earlyhints.Send(w,
        `</styles.css>; rel="preload"; as="style"`,
        `</app.js>; rel="preload"; as="script"`,
    )

    // Build the final response.
    return zh.Render.JSON(w, http.StatusOK, data)
}
```

`Send` writes the 103 response only when at least one non-empty link is provided. Otherwise it does nothing.

Use `SendLinks` for the typed form:

```go
earlyhints.SendLinks(w,
    earlyhints.Link{URI: "/styles.css", Rel: "preload", Params: []string{`as="style"`}},
    earlyhints.Link{URI: "https://cdn.example.com", Rel: "preconnect"},
)
```

`Link.String` renders the header value as `<uri>; rel="..."; param`.

## Final response headers

Per RFC 8297, headers set for the informational response are not cleared before the final response. The `Link` headers remain visible there, so the final response also advertises the preloads.

## Middleware

zerohttp's response writer forwards 1xx responses immediately, so Early Hints work with middleware built on it. Middleware with its own response writer may treat 103 as the final status; avoid such middleware on routes that send Early Hints.

## API reference

[`earlyhints` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/earlyhints)
