package mediatype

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

// New creates a media type middleware with the provided configuration.
// It validates the Accept header against allowed patterns and responds with
// 406 Not Acceptable if no allowed representation is acceptable to the client.
// When ValidateContentType is true, it also requires the request to carry a
// valid Content-Type that matches the allowed patterns and responds with
// 415 Unsupported Media Type otherwise.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("mediatype.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "MediaType")

	allowed := normalizePatterns(c.AllowedTypes)
	hasAllowed := len(allowed) > 0

	defaultType := strings.ToLower(strings.TrimSpace(c.DefaultType))
	if defaultType != "" {
		mediaType, _, err := mime.ParseMediaType(defaultType)
		if err != nil || strings.Contains(mediaType, "*") {
			panic("MediaType: DefaultType must be a concrete media type")
		}
		defaultType = mediaType
		if hasAllowed && !matchesAllowed(defaultType, allowed) {
			panic("MediaType: DefaultType must match AllowedTypes")
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			acceptValues := r.Header.Values(httpx.HeaderAccept)
			entries := negotiate.Parse(acceptValues)
			rawAccept := strings.Join(acceptValues, ",")
			acceptPresent := strings.Trim(rawAccept, " \t,") != ""

			negotiatedType := defaultType
			if acceptPresent {
				if hasAllowed {
					if len(entries) == 0 {
						notAcceptable(w, r, c.AllowedTypes)
						return
					}

					if acceptsAnyType(entries) && acceptableDefault(entries, true, defaultType) {
						negotiatedType = defaultType
					} else {
						selected, acceptable := selectRepresentation(entries, allowed)
						if !acceptable {
							notAcceptable(w, r, c.AllowedTypes)
							return
						}
						if selected == "" && matchesAllowed(defaultType, allowed) &&
							acceptableDefault(entries, true, defaultType) {
							// Only a wildcard allowed pattern matched. Name the
							// configured default when the client accepts it.
							selected = defaultType
						}
						negotiatedType = selected
					}
				} else if selected, ok := selectClientType(entries); ok {
					negotiatedType = selected
				} else if acceptableDefault(entries, true, defaultType) {
					negotiatedType = defaultType
				}
			}

			effectiveType := negotiatedType
			if c.ResponseTypeFunc != nil {
				effectiveType = c.ResponseTypeFunc(negotiatedType)
			}
			if c.ResponseTypeHeader != "" && effectiveType != "" {
				w.Header().Set(c.ResponseTypeHeader, effectiveType)
			}

			// ValidateContentType applies whenever a body is present. An empty
			// AllowedTypes list disables the whitelist but not the requirement
			// for a syntactically valid, concrete Content-Type.
			if c.ValidateContentType && hasBody(r) {
				contentType, ok := requestContentType(r)
				if !ok || (hasAllowed && !matchesAllowed(contentType, allowed)) {
					unsupportedMediaType(w, r, c.AllowedTypes)
					return
				}
			}

			// Normalize Accept so handlers receive a concrete type when the
			// client expressed no preference beyond accepting any type.
			if defaultType != "" &&
				(!acceptPresent || (acceptsAnyType(entries) && qualityPositive(entries, defaultType))) {
				r.Header.Set(httpx.HeaderAccept, defaultType)
			}

			next.ServeHTTP(w, r)
		})
	}
}

func notAcceptable(w http.ResponseWriter, r *http.Request, allowedTypes []string) {
	detail := problem.NewDetail(http.StatusNotAcceptable, "Not Acceptable")
	detail.Detail = "The requested media type is not supported"
	if len(allowedTypes) > 0 {
		// NOTE: Accept header in response is non-standard here but commonly used
		// to indicate what Content-Types the server accepts.
		w.Header().Set(httpx.HeaderAccept, strings.Join(allowedTypes, ", "))
	}
	_ = detail.RenderAuto(w, r)
}

func unsupportedMediaType(w http.ResponseWriter, r *http.Request, allowedTypes []string) {
	detail := problem.NewDetail(http.StatusUnsupportedMediaType, "Unsupported Media Type")
	detail.Detail = "The request body content type is not supported"
	if len(allowedTypes) > 0 {
		// NOTE: Accept header in response is non-standard here but commonly used
		// to indicate what Content-Types the server accepts for the request body.
		w.Header().Set(httpx.HeaderAccept, strings.Join(allowedTypes, ", "))
	}
	_ = detail.RenderAuto(w, r)
}

// normalizePatterns prepares server-side media type patterns for matching.
func normalizePatterns(patterns []string) []string {
	result := make([]string, 0, len(patterns))
	for _, p := range patterns {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		result = append(result, p)
	}
	return result
}

// matchesAllowed reports whether a concrete media type matches an allowed
// pattern.
func matchesAllowed(mediaType string, allowed []string) bool {
	for _, pattern := range allowed {
		if negotiate.Match(pattern, mediaType) {
			return true
		}
	}
	return false
}

// selectRepresentation chooses the allowed representation the client prefers.
// It returns ok=false when no representation is acceptable, including when
// every matching range carries q=0. The returned media type is always concrete;
// when only a wildcard allowed pattern matches, it returns an empty type and
// lets the caller fall back to the default.
func selectRepresentation(entries []negotiate.Entry, allowed []string) (string, bool) {
	var (
		best  string
		bestQ float64
		found bool
	)

	consider := func(mediaType string, q float64) {
		if q <= 0 {
			return
		}
		if !found || q > bestQ {
			best, bestQ, found = mediaType, q, true
		}
	}

	// Concrete types named by the client, in client order. The exact range
	// wins, so a q=0 refusal of a concrete type is honored even when a
	// wildcard range would otherwise accept it.
	for _, entry := range entries {
		if entry.Q <= 0 || strings.Contains(entry.MediaType, "*") {
			continue
		}
		if !matchesAllowed(entry.MediaType, allowed) {
			continue
		}
		q, ok := negotiate.Quality(entries, entry.MediaType)
		if !ok {
			continue
		}
		consider(entry.MediaType, q)
	}

	// Concrete server types matched by client wildcard ranges, in config order.
	for _, pattern := range allowed {
		if strings.Contains(pattern, "*") {
			continue
		}
		q, ok := negotiate.Quality(entries, pattern)
		if !ok {
			continue
		}
		consider(pattern, q)
	}

	if found {
		return best, true
	}

	// A wildcard allowed pattern can still accept the request even when no
	// concrete representation can be named for the response header. Concrete
	// allowed types were already resolved above with Quality, so a wildcard
	// client range cannot revive a type the client refused with q=0.
	for _, pattern := range allowed {
		if !strings.Contains(pattern, "*") {
			continue
		}
		for _, entry := range entries {
			if entry.Q <= 0 {
				continue
			}
			if negotiate.Match(pattern, entry.MediaType) || negotiate.Match(entry.MediaType, pattern) {
				return "", true
			}
		}
	}
	return "", false
}

// selectClientType returns the concrete type the client prefers when the
// server has no allowed type list. Wildcard ranges cannot be reported as a
// negotiated type and are skipped.
func selectClientType(entries []negotiate.Entry) (string, bool) {
	var (
		best  string
		bestQ float64
		found bool
	)
	for _, entry := range entries {
		if entry.Q <= 0 || strings.Contains(entry.MediaType, "*") {
			continue
		}
		if !found || entry.Q > bestQ {
			best, bestQ, found = entry.MediaType, entry.Q, true
		}
	}
	return best, found
}

// acceptsAnyType reports whether the client accepted any type with a positive
// quality and expressed no other positive preference.
func acceptsAnyType(entries []negotiate.Entry) bool {
	saw := false
	for _, entry := range entries {
		if entry.Q <= 0 {
			continue
		}
		if entry.MediaType != "*/*" {
			return false
		}
		saw = true
	}
	return saw
}

func qualityPositive(entries []negotiate.Entry, mediaType string) bool {
	q, found := negotiate.Quality(entries, mediaType)
	return found && q > 0
}

// acceptableDefault reports whether the default type may be used for the
// negotiated response header. Without an Accept header anything is allowed;
// otherwise the client must still accept the default.
func acceptableDefault(entries []negotiate.Entry, acceptPresent bool, defaultType string) bool {
	if defaultType == "" {
		return false
	}
	if !acceptPresent {
		return true
	}
	return qualityPositive(entries, defaultType)
}

// hasBody reports whether the request carries a body that should be validated.
func hasBody(r *http.Request) bool {
	// ContentLength != 0 covers explicit sizes (> 0) and unknown chunked
	// bodies (-1). Go sets ContentLength = -1 for chunked encoding.
	return r.ContentLength != 0 && r.Body != nil && r.Body != http.NoBody
}

// requestContentType parses and validates the request Content-Type header.
// A missing or malformed header, or a wildcard type, is rejected.
func requestContentType(r *http.Request) (string, bool) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get(httpx.HeaderContentType))
	if err != nil {
		return "", false
	}
	mediaType = strings.ToLower(mediaType)
	if mediaType == "" || strings.Contains(mediaType, "*") {
		return "", false
	}
	return mediaType, true
}

// VendorShortType extracts a short identifier from a vendor media type.
// It is intended for use as a ResponseTypeFunc.
//
//	"application/vnd.app.v1+json" -> "app.v1"
//	"application/vnd.app.v2+json" -> "app.v2"
//	"application/json"            -> "application/json" (not a vendor type, returned as-is)
func VendorShortType(mediaType string) string {
	s := strings.TrimPrefix(mediaType, "application/vnd.")
	if s == mediaType {
		// Not a vnd type, return as-is
		return mediaType
	}
	s, _, _ = strings.Cut(s, "+")
	return s
}
