package main

import (
	"context"
	"log"
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/servertiming"
)

func main() {
	app := zh.New()

	// Add a "total" metric to every response.
	app.Use(servertiming.New())

	// Handler metrics are recorded with AddDuration or Start.
	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		defer servertiming.Start(r.Context(), "handler")()

		time.Sleep(5 * time.Millisecond)

		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message": "check the Server-Timing response header",
		})
	}))

	// Simulate a database call and report it as its own metric.
	app.GET("/users", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		start := time.Now()
		time.Sleep(10 * time.Millisecond)
		servertiming.AddDuration(r.Context(), "db", time.Since(start))

		return zh.R.JSON(w, http.StatusOK, []map[string]string{
			{"id": "1", "name": "Alice"},
			{"id": "2", "name": "Bob"},
		})
	}))

	log.Fatal(app.Start(context.Background()))
}
