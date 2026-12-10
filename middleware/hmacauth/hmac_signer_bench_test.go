package hmacauth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/httpx"
)

// BenchmarkHMACSigner_BuildCanonicalRequest measures canonical request building
func BenchmarkHMACSigner_BuildCanonicalRequest(b *testing.B) {
	b.Run("Simple", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
		req.Host = "example.com"
		signedHeaders := []string{"host", "x-timestamp"}
		bodyHash := "UNSIGNED-PAYLOAD"
		headers := canonicalHeaders(req, signedHeaders, httpx.HeaderXTimestamp, time.Time{})
		credential := credentialString("test-key", time.Date(2026, 3, 7, 12, 0, 0, 0, time.UTC))

		b.ReportAllocs()
		b.ResetTimer()

		for b.Loop() {
			_ = buildCanonicalRequest(req, req.URL.Query(), credential, headers, bodyHash)
		}
	})

	b.Run("WithQueryParams", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodGet, "/api/test?foo=bar&baz=qux", nil)
		req.Host = "example.com"
		signedHeaders := []string{"host", "x-timestamp"}
		bodyHash := "UNSIGNED-PAYLOAD"
		headers := canonicalHeaders(req, signedHeaders, httpx.HeaderXTimestamp, time.Time{})
		credential := credentialString("test-key", time.Date(2026, 3, 7, 12, 0, 0, 0, time.UTC))

		b.ReportAllocs()
		b.ResetTimer()

		for b.Loop() {
			_ = buildCanonicalRequest(req, req.URL.Query(), credential, headers, bodyHash)
		}
	})

	b.Run("WithContentType", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodPost, "/api/test", nil)
		req.Host = "example.com"
		req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		signedHeaders := []string{"host", "x-timestamp", "content-type"}
		bodyHash := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
		headers := canonicalHeaders(req, signedHeaders, httpx.HeaderXTimestamp, time.Time{})
		credential := credentialString("test-key", time.Date(2026, 3, 7, 12, 0, 0, 0, time.UTC))

		b.ReportAllocs()
		b.ResetTimer()

		for b.Loop() {
			_ = buildCanonicalRequest(req, req.URL.Query(), credential, headers, bodyHash)
		}
	})
}

// BenchmarkHMACSigner_GenerateSignature measures full signature generation
func BenchmarkHMACSigner_GenerateSignature(b *testing.B) {
	tests := []struct {
		name   string
		algo   HashAlgorithm
		secret string
	}{
		{"SHA256", SHA256, "test-secret-that-is-32-bytes-long!!"},
		{"SHA384", SHA384, "test-secret-that-is-48-bytes-long-for-sha384-algo!"},
		{"SHA512", SHA512, "test-secret-that-is-64-bytes-long-for-the-sha512-algorithm-use!!"},
	}

	for _, tt := range tests {
		b.Run(tt.name, func(b *testing.B) {
			signer := NewSignerWithAlgorithm("test-key", tt.secret, tt.algo)
			req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
			req.Host = "example.com"

			b.ReportAllocs()
			b.ResetTimer()

			for b.Loop() {
				r := httptest.NewRequest(http.MethodGet, "/api/test", nil)
				r.Host = "example.com"
				_, _ = signer.GenerateSignature(r, time.Now().UTC())
			}
		})
	}
}
