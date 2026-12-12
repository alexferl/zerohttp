package csrf

import (
	"net/http"
	"slices"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// Config holds configuration for CSRF protection
type Config struct {
	// CookieName is the name of the CSRF cookie
	// Default: "csrf_token"
	CookieName string

	// CookieMaxAge is the max age of the CSRF cookie in seconds.
	// Set to 0 to use a session cookie.
	// Use a pointer to distinguish between "not set" and an explicit 0.
	// Default: 86400 (24 hours)
	CookieMaxAge *int

	// CookieDomain sets the domain for the CSRF cookie
	// Default: "" (current domain only)
	CookieDomain string

	// CookiePath sets the path for the CSRF cookie
	// Default: "/"
	CookiePath string

	// CookieSecure sets the Secure flag on the cookie
	// Default: true (recommended for HTTPS)
	// Use a pointer to distinguish between "not set" and "explicitly set to false"
	CookieSecure *bool

	// CookieSameSite sets the SameSite attribute
	// Default: http.SameSiteStrictMode
	CookieSameSite http.SameSite

	// TokenLookup allows extracting token from multiple sources
	// Format: "<source>:<name>" where source is "header", "form", or "query"
	// The form source reads only the request body, never the URL query string.
	// Default: "header:X-CSRF-Token"
	TokenLookup string

	// ErrorHandler is called when CSRF validation fails
	// Default: Returns 403 Forbidden with RFC 9457 Problem Details
	ErrorHandler http.HandlerFunc

	// ExcludedPaths contains paths that skip CSRF validation.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where CSRF validation is explicitly applied.
	// If set, CSRF will only be validated for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, CSRF applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// ExcludedMethods contains HTTP methods that skip CSRF validation
	// Default: []string{http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace}
	ExcludedMethods []string

	// HMACKey is the secret key used for HMAC signing (REQUIRED)
	// Must be set explicitly and be at least 32 bytes. The middleware panics
	// otherwise. Use a 32-byte key from environment variables or secure
	// storage. All servers in a cluster must use the same key.
	HMACKey []byte

	// TokenGenerator is an optional function for generating CSRF tokens.
	// Defaults to crypto-secure random generation in the built-in format.
	// A custom generator must produce tokens that the configured
	// TokenValidator accepts. The built-in validator requires the token to be
	// base64url-encoded 32 random bytes followed by their HMAC-SHA256
	// signature.
	TokenGenerator func(key []byte) (string, error)

	// TokenValidator validates a cookie and request token pair. Set it
	// together with TokenGenerator when tokens are not produced in the
	// built-in format. The validator must compare tokens in constant time and
	// must reject tokens that are not authentic.
	// Default: the built-in HMAC-signed format.
	TokenValidator func(cookieToken, requestToken string, key []byte) bool

	// MaxFormSize bounds the request body read when TokenLookup uses the form
	// source. It keeps an unauthenticated request from making the middleware
	// parse an arbitrarily large form before the token is compared. Use a
	// header lookup for large uploads, or raise the limit when the token must
	// travel in the form. A zero value uses the default; a negative value
	// panics.
	// Default: 1 MiB
	MaxFormSize int64

	// TokenResponseHeader, when non-empty, is the response header that carries
	// the current CSRF token. On validated mutating requests the existing token
	// is reused; on safe requests it is the existing token or a newly issued
	// one. Rejected mutating requests also carry a usable token, so an SPA can
	// resynchronize and retry. This lets a single-page app read the token even
	// though the cookie is HttpOnly.
	// Default: "" (disabled)
	TokenResponseHeader string
}

// DefaultConfig returns the default values for CSRF configuration
func DefaultConfig() Config {
	return Config{
		CookieName:          "csrf_token",
		CookieMaxAge:        new(86400), // 24 hours
		CookieDomain:        "",
		CookiePath:          "/",
		CookieSecure:        new(true),
		CookieSameSite:      http.SameSiteStrictMode,
		TokenLookup:         "header:X-CSRF-Token",
		ErrorHandler:        nil,
		ExcludedPaths:       []string{},
		IncludedPaths:       []string{},
		ExcludedMethods:     []string{http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace},
		HMACKey:             nil,
		TokenGenerator:      nil,
		TokenValidator:      nil,
		MaxFormSize:         1 << 20, // 1 MiB
		TokenResponseHeader: "",
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.CookieName != "" {
		d.CookieName = c.CookieName
	}
	if c.CookieMaxAge != nil {
		d.CookieMaxAge = zconfig.ClonePtr(c.CookieMaxAge)
	}
	if c.CookieDomain != "" {
		d.CookieDomain = c.CookieDomain
	}
	if c.CookiePath != "" {
		d.CookiePath = c.CookiePath
	}
	if c.CookieSecure != nil {
		d.CookieSecure = zconfig.ClonePtr(c.CookieSecure)
	}
	if c.CookieSameSite != 0 {
		d.CookieSameSite = c.CookieSameSite
	}
	if c.TokenLookup != "" {
		d.TokenLookup = c.TokenLookup
	}
	if c.ErrorHandler != nil {
		d.ErrorHandler = c.ErrorHandler
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	if c.ExcludedMethods != nil {
		d.ExcludedMethods = slices.Clone(c.ExcludedMethods)
	}
	if c.HMACKey != nil {
		d.HMACKey = slices.Clone(c.HMACKey)
	}
	if c.TokenGenerator != nil {
		d.TokenGenerator = c.TokenGenerator
	}
	if c.TokenValidator != nil {
		d.TokenValidator = c.TokenValidator
	}
	if c.MaxFormSize != 0 {
		d.MaxFormSize = c.MaxFormSize
	}
	if c.TokenResponseHeader != "" {
		d.TokenResponseHeader = c.TokenResponseHeader
	}
	return d
}
