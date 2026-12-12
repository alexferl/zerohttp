package contentcharset

import (
	"net/http"
	"slices"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// New creates a content charset middleware with the provided configuration that validates request charset and returns
// 415 Unsupported Media Type if the charset doesn't match the allowed list
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("contentcharset.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "ContentCharset")

	// Normalize charsets to lowercase
	normalizedCharsets := make([]string, len(c.Charsets))
	for i, charset := range c.Charsets {
		normalizedCharsets[i] = strings.ToLower(charset)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			if !contentEncoding(r.Header.Get(httpx.HeaderContentType), normalizedCharsets...) {
				detail := problem.NewDetail(http.StatusUnsupportedMediaType, "Unsupported charset")
				if len(c.Charsets) > 0 {
					// Accept-Post advertises media types, not charsets, so the
					// supported values belong in the problem details body.
					detail.Set("allowedCharsets", c.Charsets)
				}
				_ = detail.RenderAuto(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Check the content encoding against a list of acceptable values
func contentEncoding(ce string, charsets ...string) bool {
	ce = strings.ToLower(ce)

	// Split on semicolons and check each part for charset
	parts := strings.SplitSeq(ce, ";")
	for part := range parts {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "charset") {
			// Handle "charset=value" or "charset = value"
			_, charset := split(part, "=")
			charset = strings.TrimSpace(charset)

			// Check if this charset is allowed
			return slices.Contains(charsets, charset) // Found charset but not allowed
		}
	}

	return slices.Contains(charsets, "")
}

// Split a string in two parts, cleaning any whitespace
func split(str, sep string) (string, string) {
	a, b, found := strings.Cut(str, sep)
	a = strings.TrimSpace(a)
	if found {
		b = strings.TrimSpace(b)
	}
	return a, b
}
