package contentencoding

import (
	"net/http"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// New creates a content encoding middleware with the provided configuration that enforces a whitelist of request Content-Encoding
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("contentencoding.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "contentencoding")

	allowedEncodings := make(map[string]struct{}, len(c.Encodings))
	for _, encoding := range c.Encodings {
		allowedEncodings[strings.TrimSpace(strings.ToLower(encoding))] = struct{}{}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			if r.ContentLength == 0 {
				next.ServeHTTP(w, r)
				return
			}

			for _, headerValue := range r.Header[httpx.HeaderContentEncoding] {
				encodings := strings.SplitSeq(headerValue, ",")
				for encoding := range encodings {
					encoding = strings.TrimSpace(strings.ToLower(encoding))
					if encoding == "" || encoding == "identity" {
						// identity means no transformation and is always
						// allowed, whether or not it is configured.
						continue
					}
					if _, ok := allowedEncodings[encoding]; !ok {
						detail := problem.NewDetail(http.StatusUnsupportedMediaType, "Unsupported content encoding")
						if len(c.Encodings) > 0 {
							w.Header().Set(httpx.HeaderAcceptEncoding, strings.Join(c.Encodings, ", "))
						}
						_ = detail.RenderAuto(w, r)
						return
					}
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}
