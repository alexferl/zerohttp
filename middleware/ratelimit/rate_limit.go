package ratelimit

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/negotiate"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/middleware/jwtauth"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// DefaultMaxKeys is the default maximum number of unique rate limit keys to store in memory.
const DefaultMaxKeys = 10000

const (
	// maxStoreKeyLength bounds the key length sent to a Store. Longer keys are
	// replaced with their SHA-256 digest, so attacker-controlled headers cannot
	// grow memory without bound.
	maxStoreKeyLength = 256

	// metricKeyLabelLimit bounds the number of distinct key labels emitted.
	// Keys beyond the limit share the "other" label.
	metricKeyLabelLimit = 1000
	metricKeyOtherLabel = "other"
)

// New creates a rate limiting middleware with the provided configuration
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("ratelimit.New", cfg); ok {
		c = user.withDefaults()
	}

	if c.Rate <= 0 {
		panic("ratelimit: rate must be positive")
	}
	if c.Window <= 0 {
		panic("ratelimit: window must be positive")
	}
	if c.MaxKeys != nil && *c.MaxKeys < 0 {
		panic("ratelimit: maxKeys must not be negative")
	}
	validateAlgorithm(c.Algorithm)

	if c.KeyExtractor == nil {
		c.KeyExtractor = IPKeyExtractor()
	}

	switch c.HeaderStyle {
	case HeaderStyleLegacy, HeaderStyleStandard, HeaderStyleBoth:
	default:
		panic("ratelimit: unknown header style " + string(c.HeaderStyle))
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "ratelimit")

	var store Store
	if c.Store != nil {
		store = c.Store
	} else {
		store = NewMemoryStore(c.Algorithm, c.Window, c.Rate, zconfig.OrDefault(c.MaxKeys, DefaultMaxKeys))
	}

	limit := Limit{Rate: c.Rate, Window: c.Window, Algorithm: c.Algorithm}
	metricLabels := newMetricKeyNamer()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			// A cache background refresh has no client and must not consume a
			// client's quota or emit request metrics.
			if mwutil.IsBackgroundRefresh(r.Context()) {
				next.ServeHTTP(w, r)
				return
			}

			key := normalizeKey(c.KeyExtractor(r))
			now := time.Now()
			result, err := store.CheckAndRecord(r.Context(), CheckRequest{
				Key:   key,
				Now:   now,
				Limit: limit,
			})
			if err != nil {
				reg.Counter("ratelimit_store_errors_total").Inc()
				if zconfig.OrDefault(c.FailOpen, false) {
					next.ServeHTTP(w, r)
					return
				}
				detail := problem.NewDetail(http.StatusServiceUnavailable, "Service Unavailable")
				detail.Detail = "The rate limit store is unavailable"
				_ = detail.RenderAuto(w, r)
				return
			}

			// Skip headers for SSE connections to avoid interfering with streaming responses
			isSSE := acceptsSSE(r.Header)

			if zconfig.OrDefault(c.IncludeHeaders, true) && !isSSE {
				switch c.HeaderStyle {
				case HeaderStyleStandard:
					setStandardHeaders(w, c, result.Remaining)
				case HeaderStyleBoth:
					setLegacyHeaders(w, c, result.Remaining, result.Reset)
					setStandardHeaders(w, c, result.Remaining)
				default:
					setLegacyHeaders(w, c, result.Remaining, result.Reset)
				}
			}

			label := metricLabels.label(key)
			reg.Gauge("ratelimit_remaining", "key").WithLabelValues(label).Set(float64(result.Remaining))

			if !result.Allowed {
				reg.Counter("ratelimit_rejected_total", "key").WithLabelValues(label).Inc()
				w.Header().Set(httpx.HeaderRetryAfter, strconv.Itoa(retryAfterSeconds(result.Reset, now)))
				detail := problem.NewDetail(c.StatusCode, c.Message)
				_ = detail.RenderAuto(w, r)
				return
			}

			reg.Counter("ratelimit_allowed_total", "key").WithLabelValues(label).Inc()
			next.ServeHTTP(w, r)
		})
	}
}

// normalizeKey hashes keys longer than maxStoreKeyLength so a client cannot
// grow store memory with arbitrarily large keys.
func normalizeKey(key string) string {
	if len(key) <= maxStoreKeyLength {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// acceptsSSE reports whether the client explicitly accepted text/event-stream
// with a positive quality. Wildcards such as */* do not count, because most
// requests that accept any type are not SSE.
func acceptsSSE(h http.Header) bool {
	for _, entry := range negotiate.Parse(h.Values(httpx.HeaderAccept)) {
		if entry.Q > 0 && entry.MediaType == httpx.MIMETextEventStream {
			return true
		}
	}
	return false
}

// retryAfterSeconds returns the Retry-After delay rounded up and never zero.
func retryAfterSeconds(resetTime, now time.Time) int {
	seconds := int(math.Ceil(resetTime.Sub(now).Seconds()))
	return max(seconds, 1)
}

// metricKeyNamer maps raw rate limit keys to bounded, hashed metric labels.
type metricKeyNamer struct {
	mu   sync.Mutex
	seen map[string]struct{}
}

func newMetricKeyNamer() *metricKeyNamer {
	return &metricKeyNamer{seen: make(map[string]struct{})}
}

func (n *metricKeyNamer) label(key string) string {
	sum := sha256.Sum256([]byte(key))
	label := hex.EncodeToString(sum[:8])

	n.mu.Lock()
	defer n.mu.Unlock()
	if _, ok := n.seen[label]; ok {
		return label
	}
	if len(n.seen) >= metricKeyLabelLimit {
		return metricKeyOtherLabel
	}
	n.seen[label] = struct{}{}
	return label
}

// KeyExtractor helpers for common rate limiting scenarios.
// These are convenience wrappers around config.KeyExtractor.

// IPKeyExtractor extracts IP address as the rate limit key.
// It uses r.RemoteAddr and strips the port so all connections from the same IP
// share the same rate limit.
//
// Forwarding headers are deliberately not read here because any client can
// forge them, which would let an attacker bypass rate limits by rotating the
// header. To rate limit by the real client IP behind a proxy, place the realip
// middleware before ratelimit; it rewrites r.RemoteAddr after validating that
// the request came from a trusted proxy.
//
// This is the default key extractor.
func IPKeyExtractor() KeyExtractor {
	return func(r *http.Request) string {
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			return host
		}
		return strings.Trim(r.RemoteAddr, "[]")
	}
}

// HeaderKeyExtractor creates a key extractor that extracts from the specified header.
// Useful for API key-based rate limiting.
//
// Example:
//
//	ratelimit.New(ratelimit.Config{
//	    KeyExtractor: ratelimit.HeaderKeyExtractor("X-API-Key"),
//	})
func HeaderKeyExtractor(header string) KeyExtractor {
	return func(r *http.Request) string {
		return r.Header.Get(header)
	}
}

// JWTSubjectKeyExtractor returns a key extractor that extracts the JWT subject claim.
// Falls back to empty string if no JWT claims are present.
// Combine with CompositeKeyExtractor for fallback behavior.
//
// Example:
//
//	// Rate limit by JWT subject, fallback to IP
//	ratelimit.New(ratelimit.Config{
//	    KeyExtractor: ratelimit.CompositeKeyExtractor(
//	        ratelimit.JWTSubjectKeyExtractor(),
//	        ratelimit.IPKeyExtractor(),
//	    ),
//	})
func JWTSubjectKeyExtractor() KeyExtractor {
	return func(r *http.Request) string {
		claims := jwtauth.GetClaims(r)
		return claims.Subject()
	}
}

// ContextKeyExtractor creates a key extractor that retrieves a value from context.
// Useful for rate limiting by authenticated user ID.
//
// Example:
//
//	ratelimit.New(ratelimit.Config{
//	    KeyExtractor: ratelimit.ContextKeyExtractor("user_id"),
//	})
func ContextKeyExtractor(key string) KeyExtractor {
	return func(r *http.Request) string {
		if val := r.Context().Value(key); val != nil {
			if s, ok := val.(string); ok {
				return s
			}
		}
		return ""
	}
}

// CompositeKeyExtractor combines multiple extractors, using the first non-empty result.
//
// Example:
//
//	// Try JWT subject first, then API key header, then IP
//	ratelimit.New(ratelimit.Config{
//	    KeyExtractor: ratelimit.CompositeKeyExtractor(
//	        ratelimit.JWTSubjectKeyExtractor(),
//	        ratelimit.HeaderKeyExtractor("X-API-Key"),
//	        ratelimit.IPKeyExtractor(),
//	    ),
//	})
func CompositeKeyExtractor(extractors ...KeyExtractor) KeyExtractor {
	return func(r *http.Request) string {
		for _, ex := range extractors {
			if key := ex(r); key != "" {
				return key
			}
		}
		return ""
	}
}

func setLegacyHeaders(w http.ResponseWriter, c Config, remaining int, resetTime time.Time) {
	w.Header().Set(httpx.HeaderXRateLimitLimit, strconv.Itoa(c.Rate))
	w.Header().Set(httpx.HeaderXRateLimitRemaining, strconv.Itoa(remaining))
	w.Header().Set(httpx.HeaderXRateLimitReset, strconv.FormatInt(resetTime.Unix(), 10))
	w.Header().Set(httpx.HeaderXRateLimitWindow, c.Window.String())
}

// setStandardHeaders emits the fields defined by the current IETF rate limit
// draft: RateLimit-Policy describes the quota policy and RateLimit reports the
// quota available when the response was generated. Fields from drafts before
// -07 (RateLimit-Limit, RateLimit-Remaining, and RateLimit-Reset) are not
// emitted, so clients never see two draft revisions mixed in one response.
func setStandardHeaders(w http.ResponseWriter, c Config, remaining int) {
	w.Header().Set(httpx.HeaderRateLimitPolicy, policyValue(c.PolicyName, c.Rate, c.Window))
	w.Header().Set(httpx.HeaderRateLimit, quotaValue(c.PolicyName, remaining, c.Window))
}

func policyName(name string) string {
	if name == "" {
		return "default"
	}
	return name
}

func windowSeconds(window time.Duration) int64 {
	return max(int64(math.Ceil(window.Seconds())), 1)
}

func policyValue(name string, rate int, window time.Duration) string {
	return `"` + escapePolicyName(policyName(name)) + `";q=` + strconv.Itoa(rate) +
		`;w=` + strconv.FormatInt(windowSeconds(window), 10)
}

func quotaValue(name string, remaining int, window time.Duration) string {
	return `"` + escapePolicyName(policyName(name)) + `";a=` + strconv.Itoa(max(remaining, 0)) +
		`;w=` + strconv.FormatInt(windowSeconds(window), 10)
}

func escapePolicyName(name string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name)
}
