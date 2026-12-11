package main

import (
	"context"
	"log"
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/versioning"
)

func main() {
	v := versioning.New(versioning.Config{
		Current:   "v2",
		MediaType: "application/vnd.example.{version}+json",
		// Health checks and other infrastructure endpoints are not versioned.
		ExcludedPaths: []string{"/health", "/metrics*"},
		Versions: []versioning.Version{
			{
				Name: "v1",
				Deprecation: versioning.Deprecation{
					Since:  time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
					Sunset: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
					Link:   "https://example.com/docs/migrate-to-v2",
				},
				Successor: "/v2/users",
			},
			{Name: "v2"},
			{Name: "v3", Retired: true, Successor: "/v2/users"},
		},
	})

	app := zh.New(zh.Config{
		ServerMiddleware: []zh.MiddlewareFunc{v.Middleware()},
	})

	app.GET("/health", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.Text(w, http.StatusOK, "ok")
	}))

	v1 := v.Group(app, "v1")
	v1.GET("/users", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, zh.M{
			"version": "v1",
			"users":   []string{"alice", "bob"},
		})
	}))

	v2 := v.Group(app, "v2")
	v2.GET("/users", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, zh.M{
			"version": "v2",
			"users": []zh.M{
				{"id": 1, "name": "alice"},
				{"id": 2, "name": "bob"},
			},
		})
	}))

	// v3 is retired, so this handler is never reached. The middleware returns
	// 410 Gone with a successor-version link for requests that select v3.
	v3 := v.Group(app, "v3")
	v3.GET("/users", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, zh.M{"version": "v3"})
	}))

	log.Fatal(app.Start(context.Background()))
}
