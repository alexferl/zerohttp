package cors

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/alexferl/zerohttp/httpx"
	zconfig "github.com/alexferl/zerohttp/internal/config"
	"github.com/alexferl/zerohttp/internal/mwutil"
	"github.com/alexferl/zerohttp/internal/problem"
	"github.com/alexferl/zerohttp/metrics"
)

// New creates a CORS middleware with the provided configuration
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig
	if len(cfg) > 0 {
		zconfig.Merge(&c, cfg[0])
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "CORS")

	allowedOriginMap := make(map[string]bool)
	allowAllOrigins := false
	for _, origin := range c.AllowedOrigins {
		if origin == "*" {
			allowAllOrigins = true
			break
		}
		allowedOriginMap[strings.ToLower(origin)] = true
	}

	allowedMethodMap := make(map[string]bool)
	for _, method := range c.AllowedMethods {
		allowedMethodMap[strings.ToUpper(method)] = true
	}

	allowedHeaderMap := make(map[string]bool)
	for _, header := range c.AllowedHeaders {
		allowedHeaderMap[strings.ToLower(header)] = true
	}

	allowedMethodsHeader := strings.Join(c.AllowedMethods, ", ")
	allowedHeadersHeader := strings.Join(c.AllowedHeaders, ", ")
	exposedHeadersHeader := strings.Join(c.ExposedHeaders, ", ")
	maxAgeHeader := strconv.Itoa(zconfig.OrDefault(c.MaxAge, 86400))

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			if !mwutil.ShouldProcessMiddleware(mwutil.OriginalPath(r), c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			origin := r.Header.Get(httpx.HeaderOrigin)

			// Only process CORS if Origin header is present
			if origin == "" {
				// No origin header means this is not a cross-origin request
				if r.Method == http.MethodOptions && c.OptionsPassthrough {
					next.ServeHTTP(w, r)
					return
				} else if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			// The response body may differ per Origin whenever we echo a
			// specific origin or use dynamic validation. Without Vary, shared
			// caches can serve one origin's CORS headers to another origin.
			// A bare "*" response is identical for every origin, so it does
			// not need Vary.
			if !allowAllOrigins || c.AllowCredentials {
				addVaryOrigin(w)
			}

			// Determine if origin is allowed
			var allowedOrigin string
			originAllowed := false

			if c.AllowOriginFunc != nil {
				// Use custom origin validator
				originAllowed = c.AllowOriginFunc(origin)
			} else if allowAllOrigins {
				originAllowed = true
			} else if allowedOriginMap[strings.ToLower(origin)] {
				originAllowed = true
			}

			if originAllowed {
				if allowAllOrigins && !c.AllowCredentials {
					// When credentials are allowed, can't use "*"
					allowedOrigin = "*"
				} else {
					allowedOrigin = origin
				}
			}

			// Set CORS headers if origin is allowed
			if allowedOrigin != "" {
				w.Header().Set(httpx.HeaderAccessControlAllowOrigin, allowedOrigin)

				if c.AllowCredentials {
					w.Header().Set(httpx.HeaderAccessControlAllowCredentials, "true")
				}

				if len(c.ExposedHeaders) > 0 {
					w.Header().Set(httpx.HeaderAccessControlExposeHeaders, exposedHeadersHeader)
				}
			}

			// Handle preflight requests
			if r.Method == http.MethodOptions {
				reg.Counter("cors_preflight_requests_total").Inc()

				if allowedOrigin == "" {
					// Origin not allowed, don't set preflight headers
					reg.Counter("cors_requests_total", "origin").WithLabelValues("rejected").Inc()
					if c.OptionsPassthrough {
						next.ServeHTTP(w, r)
						return
					}
					w.WriteHeader(http.StatusNoContent)
					return
				}

				// Check if requested method is allowed
				requestMethod := r.Header.Get(httpx.HeaderAccessControlRequestMethod)
				if requestMethod != "" && !allowedMethodMap[strings.ToUpper(requestMethod)] {
					detail := problem.NewDetail(http.StatusMethodNotAllowed, "Method not allowed")
					w.Header().Set(httpx.HeaderAllow, allowedMethodsHeader)
					_ = detail.RenderAuto(w, r)
					return
				}

				// Check if requested headers are allowed
				requestHeaders := r.Header.Get(httpx.HeaderAccessControlRequestHeaders)
				if requestHeaders != "" {
					headers := strings.Split(requestHeaders, ",")
					for _, header := range headers {
						header = strings.ToLower(strings.TrimSpace(header))
						if !allowedHeaderMap[header] {
							detail := problem.NewDetail(http.StatusForbidden, "Request header not allowed")
							_ = detail.RenderAuto(w, r)
							return
						}
					}
				}

				// Set preflight response headers
				w.Header().Set(httpx.HeaderAccessControlAllowMethods, allowedMethodsHeader)
				w.Header().Set(httpx.HeaderAccessControlAllowHeaders, allowedHeadersHeader)
				w.Header().Set(httpx.HeaderAccessControlMaxAge, maxAgeHeader)

				if c.OptionsPassthrough {
					next.ServeHTTP(w, r)
					return
				}

				w.WriteHeader(http.StatusNoContent)
				return
			}

			// For actual requests, record origin result
			if origin != "" {
				result := "allowed"
				if allowedOrigin == "" {
					result = "rejected"
				}
				reg.Counter("cors_requests_total", "origin").WithLabelValues(result).Inc()
			}

			next.ServeHTTP(w, r)
		})
	}
}

// addVaryOrigin appends Origin to the Vary header if it is not already present.
func addVaryOrigin(w http.ResponseWriter) {
	for _, value := range w.Header().Values(httpx.HeaderVary) {
		for token := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), httpx.HeaderOrigin) {
				return
			}
		}
	}
	w.Header().Add(httpx.HeaderVary, httpx.HeaderOrigin)
}
