---
title: Installation
weight: 1
---

## Requirements

- Go 1.27 or later
- No other dependencies

## Install

```shell
go get github.com/alexferl/zerohttp
```

zerohttp is a single module with no external dependencies. Import it with
whatever alias you prefer:

```go
import zh "github.com/alexferl/zerohttp"
```

## Verify

Create a minimal server and run it:

```go
package main

import (
    "context"
    "log"
    "net/http"

    zh "github.com/alexferl/zerohttp"
)

func main() {
    app := zh.New()
    app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
        return zh.R.Text(w, http.StatusOK, "ok")
    }))
    log.Fatal(app.Start(context.Background()))
}
```

`zh.New()` applies secure defaults and listens on `:8080`. See
[Quick Start]({{< ref "/docs/getting-started/quick-start" >}}) for a full example.

## Next

- [Quick Start]({{< ref "/docs/getting-started/quick-start" >}}): build a small API with routing, binding, and errors.
- [Configuration]({{< ref "/docs/guides/configuration" >}}): change the address, TLS, and defaults.
- [Middleware]({{< ref "/docs/middleware" >}}): see what is available.
