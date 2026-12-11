package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
)

func main() {
	app := zh.New(
		zh.Config{
			HTTP: zh.HTTPConfig{Addr: "localhost:8080"},
			TLS: zh.TLSConfig{
				Addr:     "localhost:8443",
				CertFile: "cert.pem",
				KeyFile:  "key.pem",
				// RedirectHTTP defaults to true for security.
				// Set RedirectHTTP: new(false) to disable automatic HTTP to HTTPS redirect.
			},
		},
	)

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, 200, zh.M{
			"message": "Hello, World!",
			"tls":     r.TLS != nil,
		})
	}))

	log.Fatal(app.Start(context.Background()))
}
