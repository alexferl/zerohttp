package contenttype

import (
	"mime"
	"net/http"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/negotiate"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// New creates a content type middleware with the provided configuration that enforces a whitelist
// of request Content-Types otherwise responds with a 415 Unsupported Media Type status.
// Each allowed content type may be a wildcard pattern such as "application/*" or
// "application/*+json". Requests with a body must carry a syntactically valid,
// concrete Content-Type that matches one of the patterns.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("contenttype.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "ContentType")

	allowedPatterns := make([]string, 0, len(c.ContentTypes))
	for _, ctype := range c.ContentTypes {
		ctype = strings.ToLower(strings.TrimSpace(ctype))
		if ctype == "" {
			continue
		}
		allowedPatterns = append(allowedPatterns, ctype)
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

			contentType, _, err := mime.ParseMediaType(r.Header.Get(httpx.HeaderContentType))
			contentType = strings.ToLower(contentType)
			if err != nil || contentType == "" || strings.Contains(contentType, "*") ||
				!matchesAny(contentType, allowedPatterns) {
				detail := problem.NewDetail(http.StatusUnsupportedMediaType, "Unsupported content type")
				if len(allowedPatterns) > 0 {
					// Accept-Post carries the full list of supported media
					// ranges, not just the first configured type.
					w.Header().Set(httpx.HeaderAcceptPost, strings.Join(allowedPatterns, ", "))
				}
				_ = detail.RenderAuto(w, r)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func matchesAny(mediaType string, patterns []string) bool {
	for _, pattern := range patterns {
		if negotiate.Match(pattern, mediaType) {
			return true
		}
	}
	return false
}
