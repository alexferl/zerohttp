# SPA (Single Page Application) Example

This example demonstrates serving a Single Page Application with embedded static files.

## Features

- Embedded static files using `embed`
- SPA mode (serves index.html for client routes outside the API prefixes)
- API routes alongside static files, with unknown API paths returning 404
- File-based ETags and range request support

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Files

The `dist/` directory contains the built SPA:

```
dist/
├── index.html
├── favicon.ico
└── assets/
    ├── app.js
    └── style.css
```

## Endpoints

| Method | Endpoint      | Description                              |
|--------|---------------|------------------------------------------|
| `GET`  | `/`           | SPA (index.html)                         |
| `GET`  | `/api/health` | API health check                         |
| `GET`  | `/*`          | SPA fallback for non-API/client routes   |

## Test Commands

### View the SPA
```bash
# Opens the SPA
curl http://localhost:8080/
```

### API endpoint
```bash
curl http://localhost:8080/api/health
```

### Static assets
```bash
curl http://localhost:8080/assets/style.css
curl http://localhost:8080/assets/app.js
```

### API and asset prefixes do not fall back to the SPA
```bash
# Unknown API route: 404, not index.html
curl -i http://localhost:8080/api/does-not-exist

# Missing asset: 404, not index.html
curl -i http://localhost:8080/assets/missing.js
```

### ETag revalidation
```bash
# The response includes an ETag header. Send it back to get a 304.
curl -i http://localhost:8080/assets/app.js
curl -i -H 'If-None-Match: "YOUR_ETAG"' http://localhost:8080/assets/app.js
```

### Range requests
```bash
curl -i -H 'Range: bytes=0-99' http://localhost:8080/assets/app.js
# Returns 206 Partial Content with a Content-Range header.
```

## SPA Behavior

When `fallback` is `true` (third argument to `Static`):
- Existing files are always served, including files under a prefix such as
  `/assets/`.
- Missing paths under the prefix arguments (`/api/` and `/assets/` in
  `main.go`) return 404 and never fall back.
- All other paths that do not name an existing file serve `index.html`.
- This enables client-side routing (React Router, Vue Router, etc.); the
  client-side router handles the URL, not the server.

Prefix matching is segment-aware, so `/api/` also excludes `/api` itself and
does not match `/apix`. To serve a directory during development, use:
`app.StaticDir("./dist", zh.StaticConfig{Fallback: true, APIPrefixes: []string{"/api/v1/"}})` when using the package alias `zh`.
