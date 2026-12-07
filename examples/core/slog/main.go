package main

import (
	"log"
	"log/slog"
	"net/http"
	"os"

	zh "github.com/alexferl/zerohttp"
	zlog "github.com/alexferl/zerohttp/log"
)

func main() {
	// slog handles level filtering and output formatting. The adapter maps
	// zerohttp's Logger methods to slog levels.
	slogLogger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}))

	logger := zlog.NewSlogLogger(slogLogger)

	app := zh.New(zh.Config{
		Logger: logger,
	})

	app.GET("/demo", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		// WithContext passes r.Context() to the slog handler. WithFields
		// attaches fields to every message from this logger.
		requestLogger := logger.
			WithContext(r.Context()).
			WithFields(zlog.F("request_id", "demo-123"))

		requestLogger.Debug("debug message", zlog.F("detail", "visible because the handler level is debug"))
		requestLogger.Info("info message", zlog.F("path", r.URL.Path))
		requestLogger.Warn("warning message", zlog.F("attempt", 1))
		requestLogger.Error("error message", zlog.E("example error"))

		return zh.R.JSON(w, http.StatusOK, zh.M{
			"message": "check the JSON log output",
		})
	}))

	log.Fatal(app.Start())
}
