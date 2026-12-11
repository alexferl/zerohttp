package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/cache"
)

const revalidateETag = `"revalidate-v1"`

var recordsVersion atomic.Int64

func main() {
	recordsVersion.Store(1)
	app := zh.New()

	// One cache for the app. Handlers set their own Cache-Control and Vary
	// headers; the configuration supplies the fallback policy.
	app.Use(cache.New(cache.Config{
		DefaultTTL:           time.Minute,
		ExcludedPaths:        []string{"/api/live"},
		Vary:                 []string{httpx.HeaderAccept},
		BypassRequestHeaders: []string{httpx.HeaderXAPIKey},
	}))

	// Origin freshness and stale-while-revalidate.
	app.GET("/api/public/data", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=30, stale-while-revalidate=60")
		return zh.R.JSON(w, http.StatusOK, map[string]any{
			"message": "freshness comes from the handler's Cache-Control",
			"time":    time.Now().UTC().Format(time.RFC3339Nano),
		})
	}))

	// Conditional revalidation. The first response is immediately stale. The
	// next request revalidates with the stored ETag, and this handler returns
	// 304 so the cache can refresh the stored headers without resending the body.
	app.GET("/api/revalidate", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		if r.Header.Get(httpx.HeaderIfNoneMatch) == revalidateETag {
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
			w.Header().Set(httpx.HeaderETag, revalidateETag)
			w.WriteHeader(http.StatusNotModified)
			return nil
		}

		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=0")
		w.Header().Set(httpx.HeaderETag, revalidateETag)
		return zh.R.JSON(w, http.StatusOK, map[string]any{
			"message": "this body survives a 304 revalidation",
			"time":    time.Now().UTC().Format(time.RFC3339Nano),
		})
	}))

	// Response Vary. The cache key combines the configured Accept field with
	// the origin's Accept-Language field.
	app.GET("/api/users/{id}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		language := r.Header.Get(httpx.HeaderAcceptLanguage)
		greeting := "Hello"
		if strings.HasPrefix(language, "fr") {
			greeting = "Bonjour"
		}
		w.Header().Set(httpx.HeaderVary, httpx.HeaderAcceptLanguage)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		return zh.R.JSON(w, http.StatusOK, map[string]any{
			"id":       r.PathValue("id"),
			"language": language,
			"greeting": greeting,
			"time":     time.Now().UTC().Format(time.RFC3339Nano),
		})
	}))

	// Unsafe methods invalidate the URL's cached variants.
	app.GET("/api/records", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		return zh.R.JSON(w, http.StatusOK, map[string]any{
			"version": recordsVersion.Load(),
			"time":    time.Now().UTC().Format(time.RFC3339Nano),
		})
	}))
	app.POST("/api/records", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		recordsVersion.Add(1)
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	// Stale-if-error. A normal request stores the response with max-age=0 and
	// a stale-if-error window. A request with X-Fail: 1 makes the handler fail;
	// the cache serves the stored response instead of the 500.
	app.GET("/api/flaky", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=0, stale-if-error=60")
		w.Header().Set(httpx.HeaderETag, `"flaky-v1"`)
		if r.Header.Get("X-Fail") == "1" {
			return zh.R.JSON(w, http.StatusInternalServerError, map[string]string{
				"error": "origin failed",
			})
		}
		return zh.R.JSON(w, http.StatusOK, map[string]any{
			"message": "served stale when the origin fails",
			"time":    time.Now().UTC().Format(time.RFC3339Nano),
		})
	}))

	// Excluded path. The cache middleware ignores it entirely.
	app.GET("/api/live", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"status":    "ok",
			"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		})
	}))

	// Long-lived config.
	app.GET("/api/config", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=3600, immutable")
		return zh.R.JSON(w, http.StatusOK, map[string]any{
			"version":     "1.0.0",
			"features":    []string{"cache", "etag", "ratelimit"},
			"maintenance": false,
		})
	}))

	// Cached HTML.
	app.GET("/page/info", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		html := fmt.Sprintf(`<!DOCTYPE html>
<html>
<head><title>Cache Demo</title></head>
<body>
<h1>Cached HTML Page</h1>
<p>Generated at: %s</p>
<p>This page is cached for 2 minutes.</p>
</body>
</html>`, time.Now().UTC().Format(time.RFC3339))
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=120")
		return zh.R.HTML(w, http.StatusOK, html)
	}))

	log.Fatal(app.Start(context.Background()))
}
