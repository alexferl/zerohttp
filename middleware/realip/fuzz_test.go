package realip

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func FuzzIPExtractors(f *testing.F) {
	f.Add("203.0.113.1", "198.51.100.1", "192.0.2.1", "for=203.0.113.1")
	f.Add("", "", "", "")
	f.Add("a,b,c", "::1", "https://example.com", `for="[2001:db8::1]:8080"`)
	f.Add(",,", ":", ":::", "for=")

	f.Fuzz(func(t *testing.T, xff, xri, xf, forwarded string) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		if xri != "" {
			req.Header.Set("X-Real-IP", xri)
		}
		if xf != "" {
			req.Header.Set("X-Forwarded", xf)
		}
		if forwarded != "" {
			req.Header.Set("Forwarded", forwarded)
		}

		_ = DefaultIPExtractor(req)
		_ = NewTrustedProxiesExtractor([]string{"127.0.0.0/8", "::1/128", "10.0.0.0/8"})(req)
		_ = XForwardedForIPExtractor(req)
		_ = XRealIPExtractor(req)
		_ = RemoteAddrIPExtractor(req)
	})
}
