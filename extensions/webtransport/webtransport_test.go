package webtransport

import (
	"context"
	"crypto/tls"

	"go.zerohttp.dev/zerohttp/v2/extensions/autocert"
)

type testServer struct{}

func (testServer) ListenAndServe() error                  { return nil }
func (testServer) ListenAndServeTLS(string, string) error { return nil }
func (testServer) Close() error                           { return nil }
func (testServer) Shutdown(context.Context) error         { return nil }
func (testServer) GetTLSConfig() *tls.Config              { return nil }
func (testServer) SetTLSConfig(*tls.Config)               {}

// The TLS config accessors are shared with HTTP/3 through autocert.
var (
	_ Server                   = testServer{}
	_ ServerWithShutdown       = testServer{}
	_ ServerWithTLSConfig      = testServer{}
	_ autocert.TLSConfigServer = testServer{}
)
