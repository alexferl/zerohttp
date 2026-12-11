package csrf

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/problem"
	"go.zerohttp.dev/zerohttp/v2/log"
	"go.zerohttp.dev/zerohttp/v2/metrics"
)

// contextKey is the key type for CSRF token in context.
type contextKey struct{}

// ContextKey is the context key for the CSRF token.
var ContextKey = contextKey{}

const (
	// defaultTokenLength is the length of the random token in bytes
	defaultTokenLength = 32
	// defaultMaxMultipartMemory is the maximum memory allocated for parsing multipart forms (32 MB)
	defaultMaxMultipartMemory = 32 << 20 // 32 MB
)

// New creates a CSRF middleware with the provided configuration that provides protection
// using the double-submit cookie pattern
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("csrf.New", cfg); ok {
		c = user.withDefaults()
	}

	// HMAC key is required - fail fast if not provided
	if len(c.HMACKey) == 0 {
		panic("CSRF: HMACKey is required. Set a fixed key in CSRFConfig{HMACKey: []byte(\"your-secret-32-bytes!!\")} " +
			"or load from environment variables. Using a random key would invalidate all tokens on server restart.")
	}
	hmacKey := c.HMACKey

	// Use injected token generator or default
	tokenGenerator := c.TokenGenerator
	if tokenGenerator == nil {
		tokenGenerator = generateToken
	}

	excludedMethodMap := make(map[string]bool)
	for _, method := range c.ExcludedMethods {
		excludedMethodMap[strings.ToUpper(method)] = true
	}

	lookupSource, lookupName := parseTokenLookup(c.TokenLookup)

	errorHandler := c.ErrorHandler
	if errorHandler == nil {
		errorHandler = defaultErrorHandler
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "CSRF")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			if excludedMethodMap[strings.ToUpper(r.Method)] {
				token, err := ensureToken(w, r, c, tokenGenerator, hmacKey)
				if err != nil {
					// Fail closed: reject request if we can't generate a token
					log.FromContext(r.Context()).Error("CSRF token generation failed", "error", err)
					reg.Counter("csrf_rejected_total", "reason").WithLabelValues("token_generation_failed").Inc()
					errorHandler(w, r)
					return
				}

				setTokenHeader(w, c, token)
				ctx := r.Context()
				ctx = context.WithValue(ctx, ContextKey, token)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			cookie, err := r.Cookie(c.CookieName)
			if err != nil || cookie.Value == "" {
				reg.Counter("csrf_rejected_total", "reason").WithLabelValues("missing_token").Inc()
				setErrorToken(w, r, c, tokenGenerator, hmacKey)
				errorHandler(w, r)
				return
			}

			requestToken := extractToken(r, lookupSource, lookupName)
			if requestToken == "" {
				reg.Counter("csrf_rejected_total", "reason").WithLabelValues("missing_token").Inc()
				setErrorToken(w, r, c, tokenGenerator, hmacKey)
				errorHandler(w, r)
				return
			}

			cookieToken := cookie.Value
			if !compareTokens(cookieToken, requestToken, hmacKey) {
				reg.Counter("csrf_rejected_total", "reason").WithLabelValues("invalid_token").Inc()
				setErrorToken(w, r, c, tokenGenerator, hmacKey)
				errorHandler(w, r)
				return
			}

			newToken, err := tokenGenerator(hmacKey)
			if err != nil {
				// Fail closed: reject request if we can't generate a token
				log.FromContext(r.Context()).Error("CSRF token generation failed", "error", err)
				reg.Counter("csrf_rejected_total", "reason").WithLabelValues("token_generation_failed").Inc()
				setErrorToken(w, r, c, tokenGenerator, hmacKey)
				errorHandler(w, r)
				return
			}
			setCSRFCookie(w, c, newToken)

			setTokenHeader(w, c, newToken)
			ctx := r.Context()
			ctx = context.WithValue(ctx, ContextKey, newToken)

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// ensureToken returns the request's current valid CSRF token. If the cookie is
// missing or was signed with a different key, it issues and stores a new one.
// This lets a browser recover after an HMACKey rotation instead of reusing a
// token that can never validate.
func ensureToken(w http.ResponseWriter, r *http.Request, c Config, tokenGenerator func([]byte) (string, error), key []byte) (string, error) {
	if cookie, err := r.Cookie(c.CookieName); err == nil && compareTokens(cookie.Value, cookie.Value, key) {
		return cookie.Value, nil
	}

	token, err := tokenGenerator(key)
	if err != nil {
		return "", err
	}
	setCSRFCookie(w, c, token)
	return token, nil
}

// setErrorToken mirrors a usable CSRF token into the configured response
// header when a mutating request is rejected. An SPA can retry with the
// header's value instead of making a separate safe request.
func setErrorToken(w http.ResponseWriter, r *http.Request, c Config, tokenGenerator func([]byte) (string, error), key []byte) {
	if c.TokenResponseHeader == "" {
		return
	}

	token, err := ensureToken(w, r, c, tokenGenerator, key)
	if err != nil {
		log.FromContext(r.Context()).Error("CSRF token generation failed", "error", err)
		return
	}
	setTokenHeader(w, c, token)
}

// Get retrieves the CSRF token from the request context
// Returns empty string if no token is present
func Get(r *http.Request) string {
	token, ok := r.Context().Value(ContextKey).(string)
	if !ok {
		return ""
	}
	return token
}

// generateToken creates a new signed CSRF token
func generateToken(key []byte) (string, error) {
	tokenBytes := make([]byte, defaultTokenLength)
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", fmt.Errorf("failed to generate CSRF token: %w", err)
	}

	mac := hmac.New(sha256.New, key)
	mac.Write(tokenBytes)
	signature := mac.Sum(nil)

	combined := append(tokenBytes, signature...)
	return base64.RawURLEncoding.EncodeToString(combined), nil
}

// validateTokenFormat checks if the token has a valid format (proper base64 and signature length)
func validateTokenFormat(token string) bool {
	data, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return false
	}

	// Must have token bytes + signature
	if len(data) < defaultTokenLength+sha256.Size {
		return false
	}

	return true
}

// compareTokens compares two tokens using constant-time comparison
func compareTokens(cookieToken, requestToken string, key []byte) bool {
	// First do a string comparison to avoid base64 decoding if tokens don't match
	if subtle.ConstantTimeCompare([]byte(cookieToken), []byte(requestToken)) != 1 {
		return false
	}

	data, err := base64.RawURLEncoding.DecodeString(cookieToken)
	if err != nil {
		return false
	}

	if len(data) < defaultTokenLength+sha256.Size {
		return false
	}

	tokenBytes := data[:defaultTokenLength]
	signature := data[defaultTokenLength:]

	mac := hmac.New(sha256.New, key)
	mac.Write(tokenBytes)
	expectedMAC := mac.Sum(nil)

	return subtle.ConstantTimeCompare(signature, expectedMAC) == 1
}

// parseTokenLookup parses the token lookup string into source and name
func parseTokenLookup(lookup string) (source, name string) {
	parts := strings.SplitN(lookup, ":", 2)
	if len(parts) != 2 {
		return "header", httpx.HeaderXCSRFToken
	}
	return strings.ToLower(parts[0]), parts[1]
}

// extractToken extracts the CSRF token from the request based on source and name
func extractToken(r *http.Request, source, name string) string {
	switch source {
	case "header":
		return r.Header.Get(name)
	case "form":
		contentType := r.Header.Get(httpx.HeaderContentType)
		if strings.HasPrefix(contentType, httpx.MIMEMultipartFormData) {
			if err := r.ParseMultipartForm(defaultMaxMultipartMemory); err != nil {
				return ""
			}
			if r.MultipartForm != nil {
				values := r.MultipartForm.Value[name]
				if len(values) > 0 {
					return values[0]
				}
			}
			return ""
		}
		if err := r.ParseForm(); err != nil {
			return ""
		}
		return r.FormValue(name)
	case "query":
		return r.URL.Query().Get(name)
	default:
		return r.Header.Get(name)
	}
}

// setTokenHeader mirrors the CSRF token into the configured response header.
// It is called before the handler so the header is present on every response,
// including errors the handler writes.
func setTokenHeader(w http.ResponseWriter, cfg Config, token string) {
	if cfg.TokenResponseHeader == "" || token == "" {
		return
	}
	w.Header().Set(cfg.TokenResponseHeader, token)
}

// setCSRFCookie sets the CSRF cookie on the response
func setCSRFCookie(w http.ResponseWriter, cfg Config, token string) {
	// Handle CookieSecure pointer - default to true if nil
	secure := true
	if cfg.CookieSecure != nil {
		secure = *cfg.CookieSecure
	}

	cookie := &http.Cookie{
		Name:     cfg.CookieName,
		Value:    token,
		MaxAge:   zconfig.OrDefault(cfg.CookieMaxAge, 86400),
		Domain:   cfg.CookieDomain,
		Path:     cfg.CookiePath,
		Secure:   secure,
		HttpOnly: true,
		SameSite: cfg.CookieSameSite,
	}
	http.SetCookie(w, cookie)
}

// defaultErrorHandler is the default handler for CSRF validation failures
func defaultErrorHandler(w http.ResponseWriter, r *http.Request) {
	detail := problem.NewDetail(http.StatusForbidden, "CSRF token is missing or invalid")
	_ = detail.RenderAuto(w, r)
}
