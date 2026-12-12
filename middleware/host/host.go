package host

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// New creates a host validation middleware with the provided configuration that validates
// the Host header to prevent DNS rebinding attacks and ensures requests target valid domains.
//
// Example:
//
//	host.New(host.Config{
//	    AllowedHosts:    []string{"api.example.com", "example.com"},
//	    AllowSubdomains: true,
//	})
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("host.New", cfg); ok {
		c = user.withDefaults()
	}

	if c.StrictPort {
		if c.Port == 0 {
			panic("zerohttp: HostValidation StrictPort requires Port to be set")
		}
		if c.Port == 80 || c.Port == 443 {
			panic("zerohttp: HostValidation StrictPort has no effect on standard ports 80/443")
		}
	}

	allowedHosts := make([]string, len(c.AllowedHosts))
	for i, h := range c.AllowedHosts {
		if err := validateAllowedHost(h); err != nil {
			panic(fmt.Sprintf("zerohttp: HostValidation invalid allowed host %q: %v", h, err))
		}
		if hostWithoutPort, _, err := net.SplitHostPort(h); err == nil {
			allowedHosts[i] = hostWithoutPort
		} else {
			if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
				allowedHosts[i] = h[1 : len(h)-1]
			} else {
				allowedHosts[i] = h
			}
		}
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "host")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			if len(allowedHosts) == 0 && !c.StrictPort {
				next.ServeHTTP(w, r)
				return
			}

			reject := func() {
				detail := problem.NewDetail(c.StatusCode, c.Message)
				_ = detail.RenderAuto(w, r)
			}

			if r.Host == "" {
				reject()
				return
			}

			hostWithoutPort, port, ok := parseHostHeader(r.Host)
			if !ok {
				reject()
				return
			}

			if c.StrictPort {
				n, err := strconv.Atoi(port)
				if err != nil || n != c.Port {
					reject()
					return
				}
			}

			if len(allowedHosts) > 0 &&
				!isValidHost(hostWithoutPort, allowedHosts, c.AllowSubdomains) {
				reject()
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// validateAllowedHost rejects malformed entries at construction time instead
// of silently never matching them.
func validateAllowedHost(h string) error {
	h = strings.TrimSpace(h)
	if h == "" {
		return fmt.Errorf("empty host")
	}
	if h == "*" {
		return nil
	}
	if strings.ContainsAny(h, " /\\") {
		return fmt.Errorf("contains whitespace or a path separator")
	}
	if strings.Contains(h, "://") {
		return fmt.Errorf("must not include a scheme")
	}

	host := h
	if withoutPort, port, err := net.SplitHostPort(h); err == nil {
		if port == "" {
			return fmt.Errorf("empty port")
		}
		if _, err := strconv.Atoi(port); err != nil {
			return fmt.Errorf("non-numeric port %q", port)
		}
		host = withoutPort
	} else if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		host = h[1 : len(h)-1]
	}
	host = strings.TrimSuffix(host, ".")
	if host == "" {
		return fmt.Errorf("empty host")
	}
	if net.ParseIP(host) != nil {
		return nil
	}

	for _, r := range host {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.', r == '-', r == '_':
		default:
			return fmt.Errorf("invalid character %q", r)
		}
	}
	return nil
}

// parseHostHeader splits a Host header into a host and an optional port. It
// rejects empty, non-numeric, and out-of-range ports and malformed IPv6
// literals instead of falling back to the raw value.
func parseHostHeader(value string) (host, port string, ok bool) {
	if h, p, err := net.SplitHostPort(value); err == nil {
		if p == "" {
			return "", "", false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", "", false
		}
		return h, p, true
	}

	if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
		h := value[1 : len(value)-1]
		if net.ParseIP(h) == nil {
			return "", "", false
		}
		return h, "", true
	}

	// Accept a bare IPv6 literal, which some clients send without brackets.
	if net.ParseIP(value) != nil {
		return value, "", true
	}
	if strings.Contains(value, ":") {
		return "", "", false
	}
	return value, "", true
}

// isValidHost checks if the given host matches any of the allowed hosts.
// If allowSubdomains is true, subdomains of allowed hosts are also valid.
func isValidHost(host string, allowedHosts []string, allowSubdomains bool) bool {
	// Normalize FQDN trailing dot (example.com. -> example.com)
	host = strings.TrimSuffix(host, ".")

	for _, allowed := range allowedHosts {
		if allowed == "*" {
			return true
		}
		allowed = strings.TrimSuffix(allowed, ".")

		if strings.EqualFold(host, allowed) {
			return true
		}

		if allowSubdomains {
			// Host is exactly "example.com" and allowed is "example.com" (already handled above)
			// Or host is "sub.example.com" and allowed is "example.com"
			if strings.HasSuffix(strings.ToLower(host), "."+strings.ToLower(allowed)) {
				return true
			}
		}
	}
	return false
}
