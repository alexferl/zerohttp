package zerohttp

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/alexferl/zerohttp/extensions/http3"
	"github.com/alexferl/zerohttp/httpx"
	zconfig "github.com/alexferl/zerohttp/internal/config"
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

// withAltSvc wraps next so HTTPS responses advertise the configured HTTP/3
// server. The header value is read under the server lock so a later
// SetHTTP3Server call is reflected.
func (s *Server) withAltSvc(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.RLock()
		value := s.altSvcHeader
		s.mu.RUnlock()

		if value != "" {
			w.Header().Set(httpx.HeaderAltSvc, value)
		}

		next.ServeHTTP(w, r)
	})
}
