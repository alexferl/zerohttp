// Package autocert provides automatic TLS certificate management via Let's Encrypt.
//
// This package defines the Manager interface that wraps golang.org/x/crypto/acme/autocert.Manager
// or any custom implementation for automatic certificate provisioning and renewal.
//
// # Usage
//
// Use with zerohttp's AutocertManager config option:
//
//	import (
//	    "golang.org/x/crypto/acme/autocert"
//	    zh "github.com/alexferl/zerohttp"
//	)
//
//	mgr := &autocert.Manager{
//	    Cache:      autocert.DirCache("/var/cache/certs"),
//	    Prompt:     autocert.AcceptTOS,
//	    HostPolicy: autocert.HostWhitelist("example.com"),
//	}
//
//	app := zh.New(zh.Config{
//	    Extensions: zh.ExtensionsConfig{
//	        AutocertManager: mgr,
//	    },
//	})
//
//	log.Fatal(app.StartAutoTLS())
//
// The Manager interface is compatible with golang.org/x/crypto/acme/autocert.Manager,
// so you can use that implementation directly or provide your own.
//
// # Hostname Warm-Up
//
// StartAutoTLS optionally warms up the certificate before starting HTTP/3 and
// WebTransport when the manager also implements HostnamesProvider. Managers
// without it, such as golang.org/x/crypto/acme/autocert.Manager, are used
// directly; their QUIC servers fetch the certificate on the first handshake.
package autocert
