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
// WebTransport servers that support autocert can implement ServerWithAutocert
// for automatic certificate management.
package webtransport
