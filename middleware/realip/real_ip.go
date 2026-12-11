package realip

import (
	"net"
	"net/http"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// New creates a real IP middleware with the provided configuration that sets
// r.RemoteAddr to the extracted real client IP.
//
// By default no proxies are trusted and the client IP is taken from
// r.RemoteAddr. When the server runs behind a load balancer or reverse proxy,
// configure Config.TrustedProxies so forwarding headers are only honored from
// those proxies.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("realip.New", cfg); ok {
		c = user.withDefaults()
	}

	extractor := c.IPExtractor
	if extractor == nil {
		if len(c.TrustedProxies) > 0 {
			extractor = NewTrustedProxiesExtractor(c.TrustedProxies)
		} else {
			extractor = RemoteAddrIPExtractor
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			realIP := extractor(r)
			if realIP == "" {
				next.ServeHTTP(w, r)
				return
			}
			// Set RemoteAddr to real IP, preserving the port for consistency
			_, port, err := net.SplitHostPort(r.RemoteAddr)
			if err == nil && port != "" {
				r.RemoteAddr = net.JoinHostPort(realIP, port)
			} else {
				r.RemoteAddr = realIP
			}
			next.ServeHTTP(w, r)
		})
	}
}
