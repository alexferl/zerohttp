package realip

import (
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// IPExtractor defines a function to extract the real client IP.
type IPExtractor func(*http.Request) string

// Config allows customization of real IP extraction
type Config struct {
	// TrustedProxies is a list of IP addresses or CIDR ranges of the proxies
	// in front of the server. Forwarding headers (X-Forwarded-For, X-Real-IP,
	// X-Forwarded, Forwarded) are only honored when the request's immediate
	// peer (r.RemoteAddr) is one of these proxies.
	//
	// Each trusted proxy must overwrite X-Real-IP and X-Forwarded rather than
	// pass client-supplied values through. X-Forwarded-For and Forwarded are
	// walked from right to left, so entries appended by untrusted clients
	// cannot spoof the address returned.
	//
	// When empty, forwarding headers are ignored and the client IP is taken
	// from r.RemoteAddr. Set this whenever the server runs behind a load
	// balancer or reverse proxy.
	//
	// Example: []string{"10.0.0.0/8", "172.16.0.0/12", "127.0.0.1", "::1"}
	//
	// Default: [] (no proxies trusted)
	TrustedProxies []string

	// IPExtractor function to extract real client IP.
	// When set, it takes precedence over TrustedProxies.
	// Default: nil (uses TrustedProxies, or r.RemoteAddr when none are set)
	IPExtractor IPExtractor
}

// DefaultConfig returns the default values for real IP configuration.
// By default no proxies are trusted, so the client IP is taken from
// r.RemoteAddr and forwarding headers supplied by clients are ignored.
func DefaultConfig() Config {
	return Config{}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.TrustedProxies != nil {
		d.TrustedProxies = slices.Clone(c.TrustedProxies)
	}
	if c.IPExtractor != nil {
		d.IPExtractor = c.IPExtractor
	}
	return d
}

// DefaultIPExtractor extracts the real client IP from various headers without
// checking whether the request came from a trusted proxy.
//
// It is unsafe when the server is reachable directly by clients, because any
// client can forge these headers. Prefer Config.TrustedProxies or
// NewTrustedProxiesExtractor. DefaultIPExtractor remains available for
// deployments where the server is only reachable through a trusted proxy.
func DefaultIPExtractor(r *http.Request) string {
	// Check X-Forwarded-For header first (most common)
	if xff := r.Header.Get(httpx.HeaderXForwardedFor); xff != "" {
		// X-Forwarded-For can contain multiple IPs, take the first one
		for part := range strings.SplitSeq(xff, ",") {
			if ip := parseIP(part); ip != "" {
				return ip
			}
		}
	}

	// Check X-Real-IP header (used by Nginx and some proxies)
	if xri := r.Header.Get(httpx.HeaderXRealIP); xri != "" {
		if ip := parseIP(xri); ip != "" {
			return ip
		}
	}

	// Check X-Forwarded header (less common)
	if xf := r.Header.Get(httpx.HeaderXForwarded); xf != "" {
		if ip := parseIP(xf); ip != "" {
			return ip
		}
	}

	// Check Forwarded header (RFC 7239 standard)
	if forwarded := r.Header.Get(httpx.HeaderForwarded); forwarded != "" {
		if ip := forwardedIP(forwarded); ip != "" {
			return ip
		}
	}

	// Fallback to RemoteAddr
	return RemoteAddrIPExtractor(r)
}

// NewTrustedProxiesExtractor returns an IPExtractor that only honors forwarding
// headers when the request's immediate peer is in trustedProxies.
//
// For X-Forwarded-For it walks the list from right to left and returns the
// first address that is not itself a trusted proxy. This prevents clients from
// spoofing the leftmost entry. Invalid proxy entries cause a panic so
// misconfiguration fails fast at startup.
func NewTrustedProxiesExtractor(trustedProxies []string) IPExtractor {
	trusted := make([]*net.IPNet, 0, len(trustedProxies))
	for _, entry := range trustedProxies {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if _, network, err := net.ParseCIDR(entry); err == nil {
			trusted = append(trusted, network)
			continue
		}
		ip := net.ParseIP(entry)
		if ip == nil {
			panic("realip: invalid trusted proxy " + strconv.Quote(entry))
		}
		bits := 32
		if ip.To4() == nil {
			bits = 128
		}
		trusted = append(trusted, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
	}

	isTrusted := func(ip net.IP) bool {
		for _, network := range trusted {
			if network.Contains(ip) {
				return true
			}
		}
		return false
	}

	return func(r *http.Request) string {
		peer := RemoteAddrIPExtractor(r)
		peerIP := net.ParseIP(peer)
		if peerIP == nil || !isTrusted(peerIP) {
			// The immediate peer is not a trusted proxy, so forwarding headers
			// cannot be trusted.
			return peer
		}

		if xff := r.Header.Get(httpx.HeaderXForwardedFor); xff != "" {
			parts := strings.Split(xff, ",")
			// Walk right to left, returning the first address that is not a
			// trusted proxy. The rightmost entries are appended by the proxies
			// closest to us, so they are the most trustworthy.
			for _, part := range slices.Backward(parts) {
				ip := parseIP(part)
				if ip == "" {
					continue
				}
				if !isTrusted(net.ParseIP(ip)) {
					return ip
				}
			}
			// Every hop is a trusted proxy; fall back to the leftmost address.
			for _, part := range parts {
				if ip := parseIP(part); ip != "" {
					return ip
				}
			}
		}

		if xri := r.Header.Get(httpx.HeaderXRealIP); xri != "" {
			if ip := parseIP(xri); ip != "" {
				return ip
			}
		}

		if xf := r.Header.Get(httpx.HeaderXForwarded); xf != "" {
			if ip := parseIP(xf); ip != "" {
				return ip
			}
		}

		if forwarded := r.Header.Get(httpx.HeaderForwarded); forwarded != "" {
			if ip := trustedForwardedIP(forwarded, isTrusted); ip != "" {
				return ip
			}
		}

		return peer
	}
}

// Common IP extractors

// RemoteAddrIPExtractor just uses r.RemoteAddr (no proxy headers)
func RemoteAddrIPExtractor(r *http.Request) string {
	if ip, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return ip
	}
	return strings.Trim(r.RemoteAddr, "[]")
}

// XForwardedForIPExtractor only checks X-Forwarded-For header.
// It trusts the header without checking the peer and is therefore spoofable
// when clients can reach the server directly.
func XForwardedForIPExtractor(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		for part := range strings.SplitSeq(xff, ",") {
			if ip := parseIP(part); ip != "" {
				return ip
			}
		}
	}
	return RemoteAddrIPExtractor(r)
}

// XRealIPExtractor only checks X-Real-IP header (Nginx style).
// It trusts the header without checking the peer and is therefore spoofable
// when clients can reach the server directly.
func XRealIPExtractor(r *http.Request) string {
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		if ip := parseIP(xri); ip != "" {
			return ip
		}
	}
	return RemoteAddrIPExtractor(r)
}

// parseIP validates value as an IP address and returns its canonical form.
// It accepts optional quotes, an optional port, and IPv6 brackets.
// It returns an empty string when value is not a valid IP.
func parseIP(value string) string {
	value = strings.TrimSpace(value)
	value = strings.Trim(value, `"`)
	if value == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	value = strings.TrimPrefix(value, "[")
	value = strings.TrimSuffix(value, "]")
	ip := net.ParseIP(value)
	if ip == nil {
		return ""
	}
	return ip.String()
}

// trustedForwardedIP walks an RFC 7239 Forwarded header from right to left,
// returning the first for= address that is not itself a trusted proxy. The
// rightmost entries are appended by the proxies closest to us, so a client
// cannot spoof them. When every hop is a trusted proxy, it falls back to the
// leftmost valid for= value.
func trustedForwardedIP(header string, isTrusted func(net.IP) bool) string {
	elements := strings.Split(header, ",")
	for _, element := range slices.Backward(elements) {
		for part := range strings.SplitSeq(element, ";") {
			part = strings.TrimSpace(part)
			value, ok := strings.CutPrefix(part, "for=")
			if !ok {
				continue
			}
			ip := parseIP(value)
			if ip == "" {
				continue
			}
			if !isTrusted(net.ParseIP(ip)) {
				return ip
			}
		}
	}

	for _, element := range elements {
		for part := range strings.SplitSeq(element, ";") {
			part = strings.TrimSpace(part)
			value, ok := strings.CutPrefix(part, "for=")
			if !ok {
				continue
			}
			if ip := parseIP(value); ip != "" {
				return ip
			}
		}
	}
	return ""
}

// forwardedIP extracts the first valid "for=" value from an RFC 7239
// Forwarded header.
func forwardedIP(header string) string {
	for element := range strings.SplitSeq(header, ",") {
		for part := range strings.SplitSeq(element, ";") {
			part = strings.TrimSpace(part)
			value, ok := strings.CutPrefix(part, "for=")
			if !ok {
				continue
			}
			if ip := parseIP(value); ip != "" {
				return ip
			}
		}
	}
	return ""
}
