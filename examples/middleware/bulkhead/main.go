package main

import (
	"context"
	"log"
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/bulkhead"
)

func main() {
	app := zh.New()

	// At most 2 requests run at once. Up to 4 more may wait for a slot for
	// 200ms before they are rejected with 503.
	app.Use(bulkhead.New(bulkhead.Config{
		Limit:         2,
		QueueSize:     4,
		WaitTimeout:   200 * time.Millisecond,
		ExcludedPaths: []string{"/unlimited"},
	}))

	app.GET("/quick", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		time.Sleep(100 * time.Millisecond)
		return zh.R.JSON(w, http.StatusOK, zh.M{
			"message": "quick request completed",
			"time":    time.Now().UTC().Format(time.RFC3339Nano),
		})
	}))

	// Slow enough to keep slots occupied while other requests arrive.
	app.GET("/slow", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		time.Sleep(2 * time.Second)
		return zh.R.JSON(w, http.StatusOK, zh.M{
			"message": "slow request completed",
			"time":    time.Now().UTC().Format(time.RFC3339Nano),
		})
	}))

	app.GET("/unlimited", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, zh.M{
			"message": "excluded from the bulkhead",
		})
	}))

	log.Fatal(app.Start(context.Background()))
}
