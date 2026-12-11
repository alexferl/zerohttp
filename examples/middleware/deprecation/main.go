package main

import (
	"context"
	"log"
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/deprecation"
)

func main() {
	app := zh.New()

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]any{
			"endpoints": []string{"/v1/users", "/v1/legacy"},
		})
	}))

	// Route-specific deprecation.
	app.GET("/v1/users", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, []map[string]string{
			{"id": "1", "name": "Alice"},
			{"id": "2", "name": "Bob"},
		})
	}),
		deprecation.New(deprecation.Config{
			Deprecation: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Sunset:      time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
			Link:        "https://example.com/deprecations/v1-users",
		}),
	)

	// Group-level deprecation.
	app.Group(func(v1 zh.Router) {
		v1.Use(deprecation.New(deprecation.Config{
			Deprecation: time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC),
			Sunset:      time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC),
			Link:        "https://example.com/deprecations/v1",
		}))

		v1.GET("/v1/legacy", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			return zh.R.JSON(w, http.StatusOK, map[string]string{
				"message": "this endpoint is deprecated",
			})
		}))
	})

	log.Fatal(app.Start(context.Background()))
}
