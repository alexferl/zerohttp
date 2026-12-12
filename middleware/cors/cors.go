package cors

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// New creates a CORS middleware with the provided configuration
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("cors.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "CORS")

	allowedOriginMap := make(map[string]bool)
	allowAllOrigins := false
	for _, origin := range c.AllowedOrigins {
		if origin == "*" {
			allowAllOrigins = true
			break
		}
		normalized, ok := normalizeOrigin(origin)
		if !ok {
			panic(fmt.Sprintf("CORS: invalid allowed origin %q", origin))
		}
		allowedOriginMap[normalized] = true
	}

	// A wildcard origin with credentials reflects every origin and makes the
	// response usable by any site. Require an explicit origin list instead.
	// AllowOriginFunc takes precedence over AllowedOrigins, so a validator
	// remains usable with the default wildcard list.
	if c.AllowCredentials && allowAllOrigins && c.AllowOriginFunc == nil {
		panic("CORS: AllowCredentials cannot be used with wildcard AllowedOrigins; set explicit origins or AllowOriginFunc")
	}

	allowedMethodMap := make(map[string]bool)
	allowAllMethods := false
	for _, method := range c.AllowedMethods {
		method = strings.ToUpper(strings.TrimSpace(method))
		if method == "*" {
			allowAllMethods = true
			continue
		}
		allowedMethodMap[method] = true
	}

	allowedHeaderMap := make(map[string]bool)
	allowAllHeaders := false
	for _, header := range c.AllowedHeaders {
		header = strings.ToLower(strings.TrimSpace(header))
		if header == "*" {
			allowAllHeaders = true
			continue
		}
		allowedHeaderMap[header] = true
	}

	allowedMethodsHeader := strings.Join(c.AllowedMethods, ", ")
	if allowAllMethods {
		allowedMethodsHeader = "*"
	}
	allowedHeadersHeader := strings.Join(c.AllowedHeaders, ", ")
	if allowAllHeaders {
		allowedHeadersHeader = "*"
	}
	exposedHeadersHeader := strings.Join(c.ExposedHeaders, ", ")
	maxAgeHeader := strconv.Itoa(zconfig.OrDefault(c.MaxAge, 86400))

	// The response differs per Origin whenever origins are matched explicitly
	// or through a validator. A bare "*" response without credentials is
	// identical for every origin and needs no Origin Vary token.
	varyByOrigin := c.AllowOriginFunc != nil || !allowAllOrigins

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			origin := r.Header.Get(httpx.HeaderOrigin)

			// Only process CORS if the Origin header is present. An OPTIONS
			// request without Origin is not a preflight request, so the
			// application decides how to answer it.
			if origin == "" {
				next.ServeHTTP(w, r)
				return
			}

			// A preflight response depends on the requested method and headers,
			// so shared caches must key on them as well as the origin. Always
			// include all three tokens for preflight responses.
			if r.Method == http.MethodOptions {
				addVary(
					w,
					httpx.HeaderOrigin,
					httpx.HeaderAccessControlRequestMethod,
					httpx.HeaderAccessControlRequestHeaders,
				)
			} else if varyByOrigin {
				addVary(w, httpx.HeaderOrigin)
			}

			// Determine if origin is allowed
			var allowedOrigin string
			originAllowed := false

			if c.AllowOriginFunc != nil {
				// Use custom origin validator
				originAllowed = c.AllowOriginFunc(origin)
			} else if allowAllOrigins {
				originAllowed = true
			} else if normalized, ok := normalizeOrigin(origin); ok && allowedOriginMap[normalized] {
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
				if requestMethod != "" && !allowAllMethods && !allowedMethodMap[strings.ToUpper(requestMethod)] {
					detail := problem.NewDetail(http.StatusMethodNotAllowed, "Method not allowed")
					w.Header().Set(httpx.HeaderAllow, allowedMethodsHeader)
					_ = detail.RenderAuto(w, r)
					return
				}

				// Check if requested headers are allowed
				requestHeaders := r.Header.Get(httpx.HeaderAccessControlRequestHeaders)
				if requestHeaders != "" && !allowAllHeaders {
					headers := strings.SplitSeq(requestHeaders, ",")
					for header := range headers {
						header = strings.ToLower(strings.TrimSpace(header))
						if !allowedHeaderMap[header] {
							detail := problem.NewDetail(http.StatusForbidden, "Request header not allowed")
							_ = detail.RenderAuto(w, r)
							return
						}
					}
				}

				// Set preflight response headers. Wildcard methods and headers
				// echo the request values so the response stays valid when
				// credentials are in use, where "*" is not treated as a
				// wildcard.
				allowMethods := allowedMethodsHeader
				if allowAllMethods && requestMethod != "" {
					allowMethods = requestMethod
				}
				allowHeaders := allowedHeadersHeader
				if allowAllHeaders && requestHeaders != "" {
					allowHeaders = requestHeaders
				}
				w.Header().Set(httpx.HeaderAccessControlAllowMethods, allowMethods)
				w.Header().Set(httpx.HeaderAccessControlAllowHeaders, allowHeaders)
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

// normalizeOrigin returns a canonical scheme://host[:port] form. It lowercases
// the scheme and host, drops a default HTTP or HTTPS port, and accepts a
// trailing slash. It reports false for values that are not origins.
func normalizeOrigin(origin string) (string, bool) {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return "", false
	}
	if origin == "null" {
		return origin, true
	}

	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil {
		return "", false
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}

	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Host)
	if h, port, err := net.SplitHostPort(host); err == nil {
		portNumber, err := strconv.Atoi(port)
		if err != nil {
			return "", false
		}
		if (scheme == "http" && portNumber == 80) || (scheme == "https" && portNumber == 443) {
			host = h
			if strings.Contains(h, ":") {
				host = "[" + h + "]"
			}
		} else {
			host = net.JoinHostPort(h, strconv.Itoa(portNumber))
		}
	}
	return scheme + "://" + host, true
}

// addVary appends each token to the Vary header unless it is already present.
func addVary(w http.ResponseWriter, tokens ...string) {
	present := make(map[string]bool)
	for _, value := range w.Header().Values(httpx.HeaderVary) {
		for token := range strings.SplitSeq(value, ",") {
			present[strings.ToLower(strings.TrimSpace(token))] = true
		}
	}

	for _, token := range tokens {
		key := strings.ToLower(token)
		if token == "" || present[key] {
			continue
		}
		w.Header().Add(httpx.HeaderVary, token)
		present[key] = true
	}
}
