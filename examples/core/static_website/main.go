package main

import (
	"context"
	"embed"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
)

//go:embed public
var publicFiles embed.FS

func main() {
	app := zh.New()

	// Static website mode - missing files fallback to index.html
	app.Static(publicFiles, "public", zh.StaticConfig{Fallback: true})

	app.NotFound(zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.Text(w, http.StatusNotFound, "The page you're looking for has gone on vacation. Try a different path!")
	}))

	log.Fatal(app.Start(context.Background()))
}
