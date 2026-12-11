package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/contentcharset"
)

func main() {
	app := zh.New()

	// Add content charset middleware that only allows UTF-8
	app.Use(contentcharset.New(contentcharset.Config{
		Charsets: []string{"utf-8"},
	}))

	app.POST("/api/data", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message": "Data received with valid charset",
		})
	}))

	log.Fatal(app.Start(context.Background()))
}
