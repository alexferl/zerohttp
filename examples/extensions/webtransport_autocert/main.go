package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/quic-go/quic-go/http3"
	"github.com/quic-go/webtransport-go"
	zh "go.zerohttp.dev/zerohttp/v2"
	zautocert "go.zerohttp.dev/zerohttp/v2/extensions/autocert"
	zwebtransport "go.zerohttp.dev/zerohttp/v2/extensions/webtransport"
	"golang.org/x/crypto/acme/autocert"
)

var (
	_ zwebtransport.Server             = (*webtransportAutocertServer)(nil)
	_ zwebtransport.ServerWithAutocert = (*webtransportAutocertServer)(nil)
	_ zautocert.Manager                = (*autocert.Manager)(nil)
)

// webtransportAutocertServer wraps quic-go's webtransport.Server to implement
// zwebtransport.ServerWithAutocert interface
type webtransportAutocertServer struct {
	server *webtransport.Server
}

func (w *webtransportAutocertServer) ListenAndServe() error {
	return w.server.ListenAndServe()
}

func (w *webtransportAutocertServer) ListenAndServeTLS(certFile, keyFile string) error {
	return w.server.ListenAndServeTLS(certFile, keyFile)
}

func (w *webtransportAutocertServer) Close() error {
	return w.server.Close()
}

func (w *webtransportAutocertServer) ListenAndServeTLSWithAutocert(manager zautocert.Manager) error {
	// Configure TLS with autocert on the underlying HTTP/3 server
	w.server.H3.TLSConfig = &tls.Config{
		GetCertificate: manager.GetCertificate,
		NextProtos:     []string{"h3"},
	}

	// webtransport.Server.ListenAndServe uses the H3's TLSConfig
	err := w.server.ListenAndServe()
	if err != nil {
		log.Printf("[ERROR] WebTransport server failed: %v", err)
	}
	return err
}

func main() {
	domain := flag.String("domain", "", "Domain name for Let's Encrypt certificate (required)")
	flag.Parse()

	if *domain == "" {
		log.Fatal("Please provide a domain name with -domain flag")
	}

	// Create autocert manager for Let's Encrypt
	mgr := &autocert.Manager{
		Cache:      autocert.DirCache("/var/cache/certs"),
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(*domain),
	}

	// Create HTTP/3 server
	h3 := &http3.Server{Addr: ":443"}

	// Create WebTransport server
	wt := &webtransport.Server{
		H3:          h3,
		CheckOrigin: func(r *http.Request) bool { return true },
	}

	// Wire WebTransport into HTTP/3 server
	webtransport.ConfigureHTTP3Server(h3)

	// Wrap the server to implement WebTransportServerWithAutocert
	wtServer := &webtransportAutocertServer{server: wt}

	// Create zerohttp app with the x/crypto autocert manager directly.
	app := zh.New(
		zh.Config{
			DisableBuiltinMiddlewares: true,
			HTTP:                      zh.HTTPConfig{Addr: ":80"}, // HTTP port for ACME challenges
			TLS: zh.TLSConfig{
				Addr: ":443", // HTTPS port
			},
			Extensions: zh.ExtensionsConfig{
				AutocertManager:    mgr,
				WebTransportServer: wtServer,
			},
		},
	)
	h3.Handler = app

	// Serve the HTML client
	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Add("Alt-Svc", `h3=":443"; ma=86400`)
		return zh.R.File(w, r, "static/index.html")
	}))

	// WebTransport endpoint - register CONNECT handler
	app.CONNECT("/wt", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		sess, err := wt.Upgrade(w, r)
		if err != nil {
			return err
		}
		go handleSession(sess)
		return nil
	}))

	// Start with AutoTLS - WebTransport starts automatically with Let's Encrypt!
	log.Fatal(app.Start(context.Background()))
}

func handleSession(sess *webtransport.Session) {
	defer sess.CloseWithError(0, "done")

	log.Printf("WebTransport session from %s", sess.RemoteAddr())

	// Handle datagrams
	go func() {
		for {
			msg, err := sess.ReceiveDatagram(context.Background())
			if err != nil {
				return
			}
			sess.SendDatagram(append([]byte("Echo: "), msg...))
		}
	}()

	// Handle streams
	for {
		stream, err := sess.AcceptStream(context.Background())
		if err != nil {
			return
		}
		go func(str *webtransport.Stream) {
			defer str.Close()
			buf := make([]byte, 1024)
			for {
				n, err := str.Read(buf)
				if n > 0 {
					msg := string(buf[:n])
					response := fmt.Sprintf("[%s] Echo: %s", time.Now().Format("15:04:05"), msg)
					str.Write([]byte(response))
				}
				if err != nil {
					return
				}
			}
		}(stream)
	}
}
