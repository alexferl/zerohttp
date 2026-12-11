---
title: Routing
weight: 1
---

zerohttp routes with Go's `net/http` `ServeMux` patterns. There is no custom
route syntax to learn, and handlers registered with `http.Handler` work
anywhere.

## Registering routes

```go
app := zh.New()

app.GET("/users", listUsers)
app.GET("/users/{id}", getUser)
app.POST("/users", createUser)
app.DELETE("/users/{id}", deleteUser)
```

The method helpers accept an `http.Handler`. Use `zh.HandlerFunc` when you want
the error-returning handler style:

```go
app.GET("/users/{id}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    id := zh.Param(r, "id")
    return zh.R.JSON(w, http.StatusOK, zh.M{"id": id})
}))
```

## Path parameters

`{name}` captures a single path segment. Read it with `zh.Param`:

```go
app.GET("/users/{id}/posts/{postID}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    userID := zh.Param(r, "id")
    postID := zh.Param(r, "postID")
    // ...
    return nil
}))
```

`{name...}` captures the rest of the path and `{$}` matches only the end of a
path. A trailing slash registers a subtree:

```go
app.GET("/files/{path...}", serveFile)
app.GET("/health/{$}", healthCheck) // /health/ only, not /health/details
app.GET("/assets/", assetsHandler)  // /assets/ and every path below it
```

Other methods on a matching path return 405 Method Not Allowed, not 404.

## Route groups

Groups share middleware and a path scope:

```go
app.Group(func(api zh.Router) {
    api.Use(authMiddleware)

    api.GET("/admin/dashboard", dashboard)
    api.GET("/admin/users", adminUsers)
})
```

Group middleware runs for routes registered inside the group. Call `Use`
before registering any routes in that scope or its nested groups. It panics
otherwise, so middleware and the chain that handles 404 and 405 responses stay
consistent.

## Per-route middleware

Any route helper takes optional middleware after the handler:

```go
app.GET("/reports", reportsHandler, authMiddleware, auditMiddleware)
```

Per-route middleware runs inside the router's global middleware.

## Not found and method not allowed

Customize the default responses:

```go
app.NotFound(zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    return zh.NewProblemDetail(http.StatusNotFound, "no such route")
}))

app.MethodNotAllowed(zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    return zh.NewProblemDetail(http.StatusMethodNotAllowed, "method not allowed")
}))
```

By default both return RFC 9457 Problem Details responses. Set them on the root
router. Calling either on a group panics, because a group has no path scope and
the catch-all serves the whole router.

## Static files

The router serves embedded and on-disk files with ETags and range support:

```go
//go:embed public
var public embed.FS

// Serve the "public" directory from the embedded FS under /static/.
app.Files("/static/", public, "public")

// Serve an on-disk directory under /assets/.
app.FilesDir("/assets/", "./assets")

// Serve an SPA from ./dist, falling back to index.html for unknown paths.
// Existing files and directory indexes are still served; missing paths under
// a prefix return the NotFound handler instead of the SPA shell. Matching is
// segment-aware, so "/api/" excludes "/api" and "/api/notes" but not "/apix".
app.StaticDir("./dist", zh.StaticConfig{
    Fallback:    true,
    APIPrefixes: []string{"/api/", "/assets/"},
})
```

`Files` and `Static` accept any `fs.FS`. Use `fs.Sub` when the filesystem
contains a subdirectory, or pass the subdirectory as the `dir` argument:

```go
dist, err := fs.Sub(public, "dist")
if err != nil {
    log.Fatal(err)
}
app.Static(dist, "", zh.StaticConfig{Fallback: true})
```

Set a cache policy for successful static responses with
`Config.StaticCacheControl`. It receives the file path and whether index.html
is being served as the SPA fallback:

```go
app := zh.New(zh.Config{
    StaticCacheControl: func(name string, fallback bool) string {
        if fallback || name == "index.html" {
            return "no-cache"
        }
        if strings.HasPrefix(name, "assets/") {
            return "public, max-age=31536000, immutable"
        }
        return ""
    },
})
```

By default, `Files` and `FilesDir` do not expose directory listings: a request
for a directory without `index.html` returns the NotFound handler. Enable
listings explicitly with `Config.StaticDirectoryListings`. `Static` and
`StaticDir` never list directories; they serve the directory's `index.html`,
the SPA fallback, or the NotFound handler instead.

`FilesDir` and `StaticDir` open on-disk directories with `os.Root`, so
symbolic links that resolve outside the served directory are not followed.
`Files` and `Static` accept any `fs.FS`; when passing `os.DirFS` yourself,
symbolic links inside that filesystem are followed, so prefer the `Dir`
variants for serving a disk directory.

See the [API reference](https://pkg.go.dev/github.com/alexferl/zerohttp) for
`Files`, `FilesDir`, `Static`, and `StaticDir`.
