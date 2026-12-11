package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	zh "go.zerohttp.dev/zerohttp/v2"
	zhlog "go.zerohttp.dev/zerohttp/v2/log"
)

func main() {
	// slog handles level filtering and output formatting. The server passes
	// this logger to every request context, so handlers can use log.FromContext.
	slogLogger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}))

	app := zh.New(zh.Config{
		Logger: slogLogger,
	})

	app.GET("/demo", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		// FromContext returns the server's logger. With attaches fields to
		// every message from this derived logger.
		requestLogger := zhlog.FromContext(r.Context()).
			With("request_id", "demo-123")

		requestLogger.Debug("debug message", "detail", "visible because the handler level is debug")
		requestLogger.Info("info message", "path", r.URL.Path)
		requestLogger.Warn("warning message", "attempt", 1)
		requestLogger.Error("error message", "error", "example error")

		return zh.Render.JSON(w, http.StatusOK, zh.M{
			"message": "check the JSON log output",
		})
	}))

	if err := app.Start(context.Background()); err != nil {
		slogLogger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
