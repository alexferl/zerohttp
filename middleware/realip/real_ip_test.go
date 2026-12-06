package realip

import (
	"net/http"
	"testing"

	"github.com/alexferl/zerohttp/zhtest"
)

func TestRealIPMiddleware(t *testing.T) {
	tests := []struct {
		name           string
		remoteAddr     string
		headers        map[string]string
		expectedRemote string
	}{
		{"basic remote addr", "192.168.1.1:12345", map[string]string{}, "192.168.1.1:12345"},
		{"X-Forwarded-For single IP", "192.168.1.1:12345", map[string]string{"X-Forwarded-For": "203.0.113.1"}, "203.0.113.1:12345"},
		{"X-Forwarded-For multiple IPs", "192.168.1.1:12345", map[string]string{"X-Forwarded-For": "203.0.113.1, 198.51.100.1, 192.168.1.1"}, "203.0.113.1:12345"},
		{"X-Real-IP header", "192.168.1.1:12345", map[string]string{"X-Real-IP": "203.0.113.2"}, "203.0.113.2:12345"},
		{"X-Forwarded header", "192.168.1.1:12345", map[string]string{"X-Forwarded": "203.0.113.3"}, "203.0.113.3:12345"},
		{"Forwarded header RFC 7239", "192.168.1.1:12345", map[string]string{"Forwarded": `for="203.0.113.4"; proto=https`}, "203.0.113.4:12345"},
		{"Forwarded header without quotes", "192.168.1.1:12345", map[string]string{"Forwarded": "for=203.0.113.5; proto=https"}, "203.0.113.5:12345"},
	}
	middleware := New(Config{
		TrustedProxies: []string{"192.168.1.0/24", "198.51.100.0/24"},
	})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := zhtest.NewRequest(http.MethodGet, "/test").WithHeaders(tt.headers).Build()
			req.RemoteAddr = tt.remoteAddr
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				zhtest.AssertEqual(t, tt.expectedRemote, r.RemoteAddr)
				w.WriteHeader(http.StatusOK)
			})
			zhtest.TestMiddlewareWithHandler(middleware, next, req)
		})
	}
}

func TestRealIPMiddlewareNoPort(t *testing.T) {
	middleware := New(Config{
		TrustedProxies: []string{"192.168.1.0/24"},
	})
	req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("X-Forwarded-For", "203.0.113.1").Build()
	req.RemoteAddr = "192.168.1.1"
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		zhtest.AssertEqual(t, "203.0.113.1", r.RemoteAddr)
		w.WriteHeader(http.StatusOK)
	})
	zhtest.TestMiddlewareWithHandler(middleware, next, req)
}

func TestRealIPCustomExtractor(t *testing.T) {
	middleware := New(Config{
		IPExtractor: func(r *http.Request) string {
			return "custom.ip.address"
		},
	})
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "192.168.1.1:12345"
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		zhtest.AssertEqual(t, "custom.ip.address:12345", r.RemoteAddr)
		w.WriteHeader(http.StatusOK)
	})
	zhtest.TestMiddlewareWithHandler(middleware, next, req)
}

func TestRealIPNilExtractor(t *testing.T) {
	middleware := New(Config{
		IPExtractor:    nil,
		TrustedProxies: []string{"192.168.1.0/24"},
	})
	req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("X-Forwarded-For", "203.0.113.1").Build()
	req.RemoteAddr = "192.168.1.1:12345"
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		zhtest.AssertEqual(t, "203.0.113.1:12345", r.RemoteAddr)
		w.WriteHeader(http.StatusOK)
	})
	zhtest.TestMiddlewareWithHandler(middleware, next, req)
}

func TestRemoteAddrIPExtractor(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		headers    map[string]string
		expectedIP string
	}{
		{"with port", "192.168.1.1:12345", map[string]string{"X-Forwarded-For": "203.0.113.1"}, "192.168.1.1"},
		{"without port", "192.168.1.1", map[string]string{"X-Forwarded-For": "203.0.113.1"}, "192.168.1.1"},
		{"IPv6 with port", "[2001:db8::1]:12345", map[string]string{}, "2001:db8::1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := zhtest.NewRequest(http.MethodGet, "/test").WithHeaders(tt.headers).Build()
			req.RemoteAddr = tt.remoteAddr
			ip := RemoteAddrIPExtractor(req)
			zhtest.AssertEqual(t, tt.expectedIP, ip)
		})
	}
}

func TestXForwardedForIPExtractor(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		headers    map[string]string
		expectedIP string
	}{
		{"X-Forwarded-For present", "192.168.1.1:12345", map[string]string{"X-Forwarded-For": "203.0.113.1, 198.51.100.1"}, "203.0.113.1"},
		{"X-Forwarded-For with spaces", "192.168.1.1:12345", map[string]string{"X-Forwarded-For": " 203.0.113.2 , 198.51.100.1"}, "203.0.113.2"},
		{"X-Forwarded-For missing", "192.168.1.1:12345", map[string]string{"X-Real-IP": "203.0.113.3"}, "192.168.1.1"},
		{"empty X-Forwarded-For", "192.168.1.1:12345", map[string]string{"X-Forwarded-For": ""}, "192.168.1.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := zhtest.NewRequest(http.MethodGet, "/test").WithHeaders(tt.headers).Build()
			req.RemoteAddr = tt.remoteAddr
			ip := XForwardedForIPExtractor(req)
			zhtest.AssertEqual(t, tt.expectedIP, ip)
		})
	}
}

func TestXRealIPExtractor(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		headers    map[string]string
		expectedIP string
	}{
		{"X-Real-IP present", "192.168.1.1:12345", map[string]string{"X-Real-IP": "203.0.113.1"}, "203.0.113.1"},
		{"X-Real-IP missing", "192.168.1.1:12345", map[string]string{"X-Forwarded-For": "203.0.113.2"}, "192.168.1.1"},
		{"empty X-Real-IP", "192.168.1.1:12345", map[string]string{"X-Real-IP": ""}, "192.168.1.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := zhtest.NewRequest(http.MethodGet, "/test").WithHeaders(tt.headers).Build()
			req.RemoteAddr = tt.remoteAddr
			ip := XRealIPExtractor(req)
			zhtest.AssertEqual(t, tt.expectedIP, ip)
		})
	}
}

func TestRealIPWithDifferentExtractors(t *testing.T) {
	tests := []struct {
		name      string
		extractor IPExtractor
		headers   map[string]string
		expected  string
	}{
		{
			"RemoteAddrIPExtractor ignores headers",
			RemoteAddrIPExtractor,
			map[string]string{"X-Forwarded-For": "203.0.113.1", "X-Real-IP": "203.0.113.2"},
			"192.168.1.1:12345",
		},
		{
			"XForwardedForIPExtractor only uses X-Forwarded-For",
			XForwardedForIPExtractor,
			map[string]string{"X-Forwarded-For": "203.0.113.1", "X-Real-IP": "203.0.113.2"},
			"203.0.113.1:12345",
		},
		{
			"XRealIPExtractor only uses X-Real-IP",
			XRealIPExtractor,
			map[string]string{"X-Forwarded-For": "203.0.113.1", "X-Real-IP": "203.0.113.2"},
			"203.0.113.2:12345",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			middleware := New(Config{
				IPExtractor: tt.extractor,
			})
			req := zhtest.NewRequest(http.MethodGet, "/test").WithHeaders(tt.headers).Build()
			req.RemoteAddr = "192.168.1.1:12345"
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				zhtest.AssertEqual(t, tt.expected, r.RemoteAddr)
				w.WriteHeader(http.StatusOK)
			})
			zhtest.TestMiddlewareWithHandler(middleware, next, req)
		})
	}
}

func TestRealIPEdgeCases(t *testing.T) {
	middleware := New(Config{
		TrustedProxies: []string{"192.168.1.0/24"},
	})
	t.Run("empty X-Forwarded-For", func(t *testing.T) {
		req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("X-Forwarded-For", "").Build()
		req.RemoteAddr = "192.168.1.1:12345"
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			zhtest.AssertEqual(t, "192.168.1.1:12345", r.RemoteAddr)
			w.WriteHeader(http.StatusOK)
		})
		zhtest.TestMiddlewareWithHandler(middleware, next, req)
	})
	t.Run("malformed Forwarded header", func(t *testing.T) {
		req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("Forwarded", "invalid-format").Build()
		req.RemoteAddr = "192.168.1.1:12345"
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			zhtest.AssertEqual(t, "192.168.1.1:12345", r.RemoteAddr)
			w.WriteHeader(http.StatusOK)
		})
		zhtest.TestMiddlewareWithHandler(middleware, next, req)
	})
	t.Run("X-Forwarded-For only commas", func(t *testing.T) {
		req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("X-Forwarded-For", ",,,").Build()
		req.RemoteAddr = "192.168.1.1:12345"
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Should handle empty gracefully
			w.WriteHeader(http.StatusOK)
		})
		zhtest.TestMiddlewareWithHandler(middleware, next, req)
	})
}

func TestRealIPDefaultTrustsNoProxies(t *testing.T) {
	middleware := New()
	req := zhtest.NewRequest(http.MethodGet, "/test").
		WithHeader("X-Forwarded-For", "203.0.113.1").
		WithHeader("X-Real-IP", "203.0.113.2").
		Build()
	req.RemoteAddr = "192.168.1.1:12345"

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Forwarding headers from an untrusted peer must be ignored.
		zhtest.AssertEqual(t, "192.168.1.1:12345", r.RemoteAddr)
		w.WriteHeader(http.StatusOK)
	})
	zhtest.TestMiddlewareWithHandler(middleware, next, req)
}

func TestRealIPIgnoresHeadersFromUntrustedPeer(t *testing.T) {
	middleware := New(Config{
		TrustedProxies: []string{"10.0.0.0/8"},
	})
	req := zhtest.NewRequest(http.MethodGet, "/test").
		WithHeader("X-Forwarded-For", "203.0.113.1").
		Build()
	req.RemoteAddr = "192.168.1.1:12345"

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		zhtest.AssertEqual(t, "192.168.1.1:12345", r.RemoteAddr)
		w.WriteHeader(http.StatusOK)
	})
	zhtest.TestMiddlewareWithHandler(middleware, next, req)
}

func TestRealIPEmptyExtractorResultKeepsRemoteAddr(t *testing.T) {
	middleware := New(Config{
		IPExtractor: func(*http.Request) string { return "" },
	})
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "192.168.1.1:12345"

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		zhtest.AssertEqual(t, "192.168.1.1:12345", r.RemoteAddr)
		w.WriteHeader(http.StatusOK)
	})
	zhtest.TestMiddlewareWithHandler(middleware, next, req)
}
