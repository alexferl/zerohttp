// Package http3 provides HTTP/3 support for zerohttp.
//
// This package defines interfaces for HTTP/3 server implementations.
// Users can plug in their own HTTP/3 implementation (e.g., github.com/quic-go/quic-go/http3).
//
// # Usage
//
// Use with zerohttp's HTTP3Server config option:
//
//	import (
//	    zh "go.zerohttp.dev/zerohttp/v2"
//	    "go.zerohttp.dev/zerohttp/v2/extensions/http3"
//	    quichttp3 "github.com/quic-go/quic-go/http3"
//	)
//
//	h3Server := &quichttp3.Server{Addr: ":443"}
//	app := zh.New(zh.Config{
//	    TLS: zh.TLSConfig{
//	        Addr:     ":443",
//	        CertFile: "cert.pem",
//	        KeyFile:  "key.pem",
//	    },
//	    Extensions: zh.ExtensionsConfig{HTTP3Server: h3Server},
//	})
//	h3Server.Handler = app
//
//	// Start with TLS - HTTP/3 starts automatically alongside HTTPS
//	log.Fatal(app.Start(ctx))
//
// HTTP/3 servers that support autocert can implement ServerWithAutocert
// for automatic certificate management.
package http3
