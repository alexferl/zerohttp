package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	zh "go.zerohttp.dev/zerohttp/v2"
)

func main() {
	// A LevelVar lets the log level change while the app is running.
	// Available levels: slog.LevelDebug, slog.LevelInfo (default),
	// slog.LevelWarn, slog.LevelError.
	level := new(slog.LevelVar)
	level.Set(slog.LevelDebug)

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: level,
	}))

	app := zh.New(zh.Config{
		Logger: logger,
	})

	app.GET("/demo", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		// These will all be logged since level is Debug.
		app.Logger().Debug("This is a debug message")
		app.Logger().Info("This is an info message")
		app.Logger().Warn("This is a warning message")
		app.Logger().Error("This is an error message")

		return zh.Render.JSON(w, http.StatusOK, zh.M{
			"message": "Check your console for log output",
		})
	}))

	app.GET("/filter", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		// Change log level to Warn - only Warn and above will show.
		level.Set(slog.LevelWarn)

		app.Logger().Debug("This debug message will NOT be logged")
		app.Logger().Info("This info message will NOT be logged")
		app.Logger().Warn("This warning message WILL be logged")
		app.Logger().Error("This error message WILL be logged")

		// Reset back to Info for other requests.
		level.Set(slog.LevelInfo)

		return zh.Render.JSON(w, http.StatusOK, zh.M{
			"message": "Check your console - only Warn and Error should appear",
		})
	}))

	if err := app.Start(context.Background()); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
