package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"github.com/rs/zerolog"
	zh "go.zerohttp.dev/zerohttp/v2"
)

func main() {
	zl := zerolog.New(zerolog.ConsoleWriter{Out: os.Stdout}).
		Level(zerolog.InfoLevel).
		With().
		Timestamp().
		Caller().
		Logger()
	logger := slog.New(NewZerologAdapter(zl))

	app := zh.New(zh.Config{
		Logger: logger,
	})

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		app.Logger().Info("I'm a log!")
		return zh.R.JSON(w, 200, zh.M{"message": "Hello, World!"})
	}))

	if err := app.Start(context.Background()); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
