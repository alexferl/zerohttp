package main

import (
	"context"
	"log"
	"net/http"

	"github.com/quic-go/quic-go/http3"
	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
)

func main() {
	certFile, keyFile := "localhost+2.pem", "localhost+2-key.pem"

	h3Server := &http3.Server{Addr: ":8443"}

	app := zh.New(
		zh.Config{
			TLS: zh.TLSConfig{
				Addr:     ":8443",
				CertFile: certFile,
				KeyFile:  keyFile,
			},
			Extensions: zh.ExtensionsConfig{
				HTTP3Server: h3Server,
			},
		},
	)
	h3Server.Handler = app

	// Add Alt-Svc header middleware to advertise HTTP/3
	app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Add(httpx.HeaderAltSvc, `h3=":8443"; ma=86400`)
			next.ServeHTTP(w, r)
		})
	})

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		_, err := w.Write([]byte("Hello over HTTP/3!\n"))
		return err
	}))

	// Start HTTPS server - HTTP/3 starts automatically!
	log.Fatal(app.Start(context.Background()))
}
