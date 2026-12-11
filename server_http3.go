// This file provides HTTP/3 server support. See [Server.Start].

package zerohttp

import (
	"go.zerohttp.dev/zerohttp/v2/extensions/autocert"
	"go.zerohttp.dev/zerohttp/v2/extensions/http3"
	"go.zerohttp.dev/zerohttp/v2/extensions/webtransport"
)

// applyHTTP3TLSConfig copies the TLS options from the server's TLSConfig to
// the HTTP/3 and WebTransport servers' TLS configs. Without it those servers
// would enforce different TLS settings than the HTTPS server: they build their
// own tls.Config, so MinVersion, CurvePreferences, SessionTicketsDisabled and
// the rest would silently not apply to HTTP/3 traffic.
//
// Servers that do not expose their TLS config are left untouched, and a QUIC
// server's config is only created when manager is non-nil (see
// applyQUICTLSConfig).
func (s *Server) applyHTTP3TLSConfig(manager autocert.Manager) {
	if s.http3Server != nil {
		if applier, ok := s.http3Server.(http3.ServerWithTLSConfig); ok {
			applyQUICTLSConfig(s.tlsOptions, applier, manager)
		}
	}
	if s.webTransportServer != nil {
		if applier, ok := s.webTransportServer.(webtransport.ServerWithTLSConfig); ok {
			applyQUICTLSConfig(s.tlsOptions, applier, manager)
		}
	}
}
