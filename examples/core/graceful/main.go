package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
)

func main() {
	app := zh.New()

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, 200, zh.M{"message": "Hello, World!"})
	}))

	// Fast endpoint - completes before shutdown timeout
	app.GET("/fast", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		time.Sleep(2 * time.Second)
		return zh.R.JSON(w, 200, zh.M{"message": "Fast response completed"})
	}))

	// Slow endpoint - takes longer than shutdown timeout
	// Note: This will be force-terminated if shutdown happens during the request
	app.GET("/slow", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		time.Sleep(10 * time.Second)
		return zh.R.JSON(w, 200, zh.M{"message": "Slow response completed"})
	}))

	// Start shuts down gracefully when the signal context is canceled.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM, syscall.SIGQUIT)
	defer stop()

	if err := app.Start(ctx); err != nil {
		app.Logger().Error("Server failed", "error", err)
		os.Exit(1)
	}
}
