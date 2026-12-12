package main

import (
	"context"
	"log"
	"net/http"

	"github.com/quic-go/quic-go/http3"
	zh "go.zerohttp.dev/zerohttp/v2"
	zhttp3 "go.zerohttp.dev/zerohttp/v2/extensions/http3"
	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// quic-go's server satisfies the base interface; AutoTLS and managed TLS
// options require an adapter that implements the optional interfaces.
var _ zhttp3.Server = (*http3.Server)(nil)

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

	// zerohttp advertises HTTP/3 on HTTPS responses automatically through the
	// Alt-Svc header. Set Extensions.HTTP3AltSvc to customize or disable it.

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		_, err := w.Write([]byte("Hello over HTTP/3!\n"))
		return err
	}))

	// Start HTTPS server - HTTP/3 starts automatically!
	log.Fatal(app.Start(context.Background()))
}
