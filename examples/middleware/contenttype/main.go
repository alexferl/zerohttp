package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/contenttype"
)

func main() {
	app := zh.New()

	// Add content type middleware that only allows JSON
	app.Use(contenttype.New(contenttype.Config{
		ContentTypes: []string{httpx.MIMEApplicationJSON},
	}))

	app.POST("/api/data", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message": "JSON data received",
		})
	}))

	log.Fatal(app.Start(context.Background()))
}
