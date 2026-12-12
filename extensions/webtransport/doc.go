// Package webtransport provides WebTransport support for zerohttp.
//
// This package defines interfaces for WebTransport server implementations.
// Users can plug in their own WebTransport implementation
// (e.g., github.com/quic-go/webtransport-go).
//
// WebTransport is a protocol providing multiplexed, low-latency, bidirectional
// communication between clients and servers over HTTP/3.
//
// # Usage
//
// Use with zerohttp's WebTransport config option:
//
//	import (
//	    zh "go.zerohttp.dev/zerohttp/v2"
//	    "go.zerohttp.dev/zerohttp/v2/extensions/webtransport"
//	    "github.com/quic-go/quic-go/http3"
//	    "github.com/quic-go/webtransport-go"
//	)
//
//	h3 := &http3.Server{Addr: ":443"}
//	wtServer := &webtransport.Server{H3: h3}
//	app := zh.New(zh.Config{
//	    TLS: zh.TLSConfig{
//	        Addr:     ":443",
//	        CertFile: "cert.pem",
//	        KeyFile:  "key.pem",
//	    },
//	    Extensions: zh.ExtensionsConfig{WebTransportServer: wtServer},
//	})
//	h3.Handler = app
//
//	// WebTransport starts automatically with TLS
//	log.Fatal(app.Start(ctx))
//
// webtransport-go's Server satisfies the base Server interface. When no
// certificate files are configured, Start calls ListenAndServe, which uses the
// server's own TLS config; this supports certificates loaded in memory.
//
// Servers that implement ServerWithShutdown drain open sessions during a
// graceful zerohttp shutdown. webtransport-go has no Shutdown method, so use
// an adapter when sessions must not be terminated abruptly.
//
// WebTransport servers that support autocert can implement ServerWithAutocert
// for automatic certificate management.
//
// Do not configure both HTTP3Server and WebTransportServer with wrappers over
// the same underlying HTTP/3 server. zerohttp starts each extension, which
// would try to bind the same QUIC address twice. Configure only the
// WebTransport extension in that case, and add the Alt-Svc header in the
// application when clients also need HTTP/3.
package webtransport
