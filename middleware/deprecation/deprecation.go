package deprecation

import (
	"net/http"
	"strconv"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
)

// New creates a deprecation middleware with the provided configuration.
//
// It adds the RFC 9745 Deprecation header, the RFC 8594 Sunset header, and a
// Link header with rel="deprecation" to matching responses.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("deprecation.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "deprecation")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			if c.ExcludedFunc != nil && c.ExcludedFunc(r) {
				next.ServeHTTP(w, r)
				return
			}

			if !c.Deprecation.IsZero() {
				w.Header().Set(httpx.HeaderDeprecation, FormatDeprecation(c.Deprecation))
			}

			if !c.Sunset.IsZero() {
				w.Header().Set(httpx.HeaderSunset, FormatSunset(c.Sunset))
			}

			if c.Link != "" {
				w.Header().Add(httpx.HeaderLink, "<"+c.Link+`>; rel="deprecation"`)
			}

			next.ServeHTTP(w, r)
		})
	}
}

// FormatDeprecation returns the Deprecation header value for t.
func FormatDeprecation(t time.Time) string {
	return "@" + strconv.FormatInt(t.Unix(), 10)
}

// FormatSunset returns the Sunset header value for t.
func FormatSunset(t time.Time) string {
	return t.UTC().Format(http.TimeFormat)
}
