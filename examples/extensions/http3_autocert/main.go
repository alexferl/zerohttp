package main

import (
	"context"
	"crypto/tls"
	"flag"
	"log"
	"net/http"

	"github.com/quic-go/quic-go/http3"
	zh "go.zerohttp.dev/zerohttp/v2"
	zautocert "go.zerohttp.dev/zerohttp/v2/extensions/autocert"
	zhttp3 "go.zerohttp.dev/zerohttp/v2/extensions/http3"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"golang.org/x/crypto/acme/autocert"
)

var (
	_ zhttp3.Server             = (*http3AutocertServer)(nil)
	_ zhttp3.ServerWithAutocert = (*http3AutocertServer)(nil)
	_ zautocert.Manager         = (*autocert.Manager)(nil)
)

// http3AutocertServer wraps quic-go's http3.Server to implement
// zhttp3.ServerWithAutocert interface
type http3AutocertServer struct {
	server *http3.Server
}

func (h *http3AutocertServer) ListenAndServe() error {
	return h.server.ListenAndServe()
}

func (h *http3AutocertServer) ListenAndServeTLS(certFile, keyFile string) error {
	return h.server.ListenAndServeTLS(certFile, keyFile)
}

func (h *http3AutocertServer) Shutdown(ctx context.Context) error {
	return h.server.Shutdown(ctx)
}

func (h *http3AutocertServer) Close() error {
	return nil
}

func (h *http3AutocertServer) ListenAndServeTLSWithAutocert(manager zautocert.Manager) error {
	tlsConfig := &tls.Config{
		GetCertificate: manager.GetCertificate,
		NextProtos:     []string{"h3"},
	}
	h.server.TLSConfig = tlsConfig

	err := h.server.ListenAndServe()
	if err != nil {
		log.Printf("[ERROR] HTTP/3 server failed: %v", err)
	}
	return err
}

func main() {
	domain := flag.String("domain", "", "Domain name for Let's Encrypt certificate (required)")
	flag.Parse()

	if *domain == "" {
		log.Fatal("Please provide a domain name with -domain flag")
	}

	// Create autocert manager for automatic certificates
	manager := &autocert.Manager{
		Cache:      autocert.DirCache("/var/cache/certs"),
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(*domain),
	}

	// Create HTTP/3 server with autocert support. The handler is set after
	// construction because it needs the zerohttp app.
	h3Server := &http3AutocertServer{server: &http3.Server{Addr: ":443"}}

	// Create zerohttp server with the x/crypto autocert manager directly.
	app := zh.New(
		zh.Config{
			HTTP: zh.HTTPConfig{Addr: ":80"},
			TLS: zh.TLSConfig{
				Addr: ":443",
			},
			Extensions: zh.ExtensionsConfig{
				AutocertManager: manager,
				HTTP3Server:     h3Server,
			},
		},
	)
	h3Server.server.Handler = app

	// Add Alt-Svc header to advertise HTTP/3 support
	app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Add(httpx.HeaderAltSvc, `h3=":443"; ma=86400`)
			next.ServeHTTP(w, r)
		})
	})

	// Add routes
	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		_, err := w.Write([]byte("Hello over HTTP/3!\n"))
		return err
	}))

	// Start server with AutoTLS (HTTP, HTTPS, and HTTP/3)
	// This starts:
	// - HTTP server on :80 (for ACME challenges and redirects)
	// - HTTPS server on :443 (HTTP/1 and HTTP/2 with AutoTLS)
	// - HTTP/3 server on :443 (if HTTP3Server implements HTTP3ServerWithAutocert)
	log.Fatal(app.Start(context.Background()))
}
