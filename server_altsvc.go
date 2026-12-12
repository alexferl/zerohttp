package zerohttp

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/extensions/http3"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// defaultAltSvcMaxAge is how long an Alt-Svc advertisement is valid by default.
const defaultAltSvcMaxAge = 24 * time.Hour

// buildAltSvcHeader returns the Alt-Svc header value advertising server, or
// an empty string when advertising is disabled or no server is configured.
func buildAltSvcHeader(server http3.Server, cfg HTTP3AltSvcConfig, tlsAddr string) string {
	if server == nil || !zconfig.OrDefault(cfg.Enabled, true) {
		return ""
	}

	port := strings.TrimPrefix(cfg.Port, ":")
	if port == "" {
		if _, p, err := net.SplitHostPort(tlsAddr); err == nil {
			port = p
		}
	}
	if port == "" {
		port = "443"
	}

	maxAge := cfg.MaxAge
	if maxAge <= 0 {
		maxAge = defaultAltSvcMaxAge
	}
	seconds := int64(math.Ceil(maxAge.Seconds()))

	return fmt.Sprintf(`h3=":%s"; ma=%d`, port, seconds)
}

// refreshAltSvcHeader recomputes the Alt-Svc value from the current HTTP/3
// configuration and TLS address. It runs at construction and again in Start
// after the TLS listener is bound, so the advertised port is the one actually
// in use, including an ephemeral port.
func (s *Server) refreshAltSvcHeader(tlsAddr string) {
	value := buildAltSvcHeader(s.http3Server, s.altSvc, tlsAddr)
	s.altSvcHeader.Store(&value)
}

// withAltSvc wraps next so HTTPS responses advertise the configured HTTP/3
// server. The header value is read atomically, so a response never takes the
// server lock and Start can update the value before serving begins.
func (s *Server) withAltSvc(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if value := s.altSvcHeader.Load(); value != nil && *value != "" {
			w.Header().Set(httpx.HeaderAltSvc, *value)
		}

		next.ServeHTTP(w, r)
	})
}
