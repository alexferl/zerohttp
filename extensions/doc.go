// Package extensions provides optional interfaces for extending zerohttp functionality.
//
// These extensions allow you to plug in third-party implementations for features
// that require external dependencies, maintaining zerohttp's core zero-dependency
// philosophy while enabling advanced use cases.
//
// # Available Extensions
//
//   - [go.zerohttp.dev/zerohttp/v2/extensions/autocert] - Automatic TLS certificate
//     management (Let's Encrypt) via golang.org/x/crypto/acme/autocert
//
//   - [go.zerohttp.dev/zerohttp/v2/extensions/http3] - HTTP/3 support via
//     github.com/quic-go/quic-go/http3
//
//   - [go.zerohttp.dev/zerohttp/v2/extensions/webtransport] - WebTransport support
//     via github.com/quic-go/webtransport-go
//
//   - [go.zerohttp.dev/zerohttp/v2/extensions/websocket] - WebSocket support
//     via github.com/gorilla/websocket
//
// # Usage
//
// Extensions are configured via Config options:
//
//	import (
//	    zh "go.zerohttp.dev/zerohttp/v2"
//	    "go.zerohttp.dev/zerohttp/v2/extensions/autocert"
//	    "go.zerohttp.dev/zerohttp/v2/extensions/http3"
//	)
//
//	// HTTP/3 with autocert. The injected server must implement the optional
//	// http3.ServerWithAutocert interface; quic-go's http3.Server needs an
//	// adapter for this.
//	mgr := &autocert.Manager{...}
//	app := zh.New(zh.Config{
//	    Extensions: zh.ExtensionsConfig{
//	        AutocertManager: mgr,
//	        HTTP3Server:     myHTTP3Adapter{server: quicServer},
//	    },
//	})
//
// Each extension package defines interfaces that third-party libraries can
// implement to integrate with zerohttp.
package extensions
