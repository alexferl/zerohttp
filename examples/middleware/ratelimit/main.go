package main

import (
	"context"
	"log"
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/ratelimit"
)

func main() {
	app := zh.New()

	// Example 1: Default rate limiting (token bucket, 100 req/min, standard headers)
	app.GET("/api/default", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return responseJSON(w, r)
	}), ratelimit.New())

	// Example 2: Strict rate limiting (10 req/second, sliding window, both header styles)
	app.GET("/api/strict", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return responseJSON(w, r)
	}), ratelimit.New(ratelimit.Config{
		Rate:           10,
		Window:         time.Second,
		Algorithm:      ratelimit.SlidingWindow,
		IncludeHeaders: new(true),
		HeaderStyle:    ratelimit.HeaderStyleBoth,
	}))

	// Example 3: Per-user rate limiting (using header)
	app.GET("/api/user", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return responseJSON(w, r)
	}), ratelimit.New(ratelimit.Config{
		Rate:           5,
		Window:         time.Minute,
		IncludeHeaders: new(true),
		KeyExtractor: func(r *http.Request) string {
			userID := r.Header.Get("X-User-ID")
			if userID == "" {
				return "anonymous"
			}
			return userID
		},
	}))

	// Example 4: Custom store (in-memory with higher limit)
	app.GET("/api/high-volume", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return responseJSON(w, r)
	}), ratelimit.New(ratelimit.Config{
		Rate:           1000,
		Window:         time.Minute,
		MaxKeys:        new(100000),
		IncludeHeaders: new(true),
	}))

	// Example 5: Exclude health check from rate limiting
	app.GET("/health", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, zh.M{"status": "healthy"})
	}), ratelimit.New(ratelimit.Config{
		Rate:           10,
		Window:         time.Second,
		ExcludedPaths:  []string{"/health", "/metrics"},
		IncludeHeaders: new(true),
	}))

	// Example 6: Legacy X-RateLimit-* headers
	app.GET("/api/legacy", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return legacyResponseJSON(w, r)
	}), ratelimit.New(ratelimit.Config{
		Rate:           5,
		Window:         time.Minute,
		IncludeHeaders: new(true),
		HeaderStyle:    ratelimit.HeaderStyleLegacy,
	}))

	log.Fatal(app.Start(context.Background()))
}

func responseJSON(w http.ResponseWriter, _ *http.Request) error {
	return zh.R.JSON(w, http.StatusOK, zh.M{
		"status":    "ok",
		"limit":     w.Header().Get(httpx.HeaderRateLimitLimit),
		"remaining": w.Header().Get(httpx.HeaderRateLimitRemaining),
		"reset":     w.Header().Get(httpx.HeaderRateLimitReset),
		"policy":    w.Header().Get(httpx.HeaderRateLimitPolicy),
	})
}

func legacyResponseJSON(w http.ResponseWriter, _ *http.Request) error {
	return zh.R.JSON(w, http.StatusOK, zh.M{
		"status":    "ok",
		"limit":     w.Header().Get(httpx.HeaderXRateLimitLimit),
		"remaining": w.Header().Get(httpx.HeaderXRateLimitRemaining),
		"reset":     w.Header().Get(httpx.HeaderXRateLimitReset),
		"window":    w.Header().Get(httpx.HeaderXRateLimitWindow),
	})
}
