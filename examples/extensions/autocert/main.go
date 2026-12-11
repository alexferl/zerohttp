package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	zautocert "go.zerohttp.dev/zerohttp/v2/extensions/autocert"
	"golang.org/x/crypto/acme/autocert"
)

var hosts = []string{
	"example.com",     // Your domain
	"www.example.com", // Additional domains
}

// The x/crypto manager satisfies the zerohttp interface without an adapter.
var _ zautocert.Manager = (*autocert.Manager)(nil)

func main() {
	// Create autocert manager for automatic Let's Encrypt certificates.
	// This requires the golang.org/x/crypto/acme/autocert package.
	manager := &autocert.Manager{
		Cache:      autocert.DirCache("/var/cache/certs"), // Certificate cache directory
		Prompt:     autocert.AcceptTOS,                    // Accept Let's Encrypt TOS
		HostPolicy: autocert.HostWhitelist(hosts...),      // Allowed hosts
	}

	app := zh.New(
		zh.Config{
			HTTP: zh.HTTPConfig{Addr: ":80"}, // HTTP port for ACME challenges
			TLS: zh.TLSConfig{
				Addr: ":443", // HTTPS port
			},
			Extensions: zh.ExtensionsConfig{
				AutocertManager: manager, // Enable auto TLS
			},
		},
	)

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, 200, zh.M{
			"message": "Hello, Auto TLS World!",
			"tls":     r.TLS != nil,
			"host":    r.Host,
		})
	}))

	// Start handles both HTTP (for ACME challenges + redirects) and HTTPS
	log.Fatal(app.Start(context.Background()))
}
