package jwtauth

import (
	"context"
	"net/http"
	"time"

	"github.com/alexferl/zerohttp/internal/mwutil"
)

// TokenType indicates the type of token being generated
type TokenType int

const (
	AccessToken TokenType = iota
	RefreshToken
)

const (
	TokenTypeRefresh = "refresh"
)

// Store is the interface for JWT token operations.
// Users implement this interface to integrate their preferred JWT library
// and handle token persistence (generation, validation, revocation).
//
// Best Practice: Validate() should return map[string]any for maximum compatibility
// with the middleware. If you return a custom type, claims normalization will
// convert it using reflection, but map[string]any is fastest and most reliable.
type Store interface {
	// Validate parses and validates a JWT token, returning the claims.
	// Returns (claims, nil) on valid token, (nil, error) on invalid.
	//
	// RECOMMENDED: Return map[string]any for best performance and compatibility.
	// The middleware will normalize any returned type to map[string]any anyway.
	Validate(ctx context.Context, token string) (JWTClaims, error)

	// Generate creates a new signed JWT token for the given claims.
	// Used for access tokens and refresh tokens.
	//
	// Note: The TTL is provided so you can set the exp claim correctly for your
	// JWT library. Some libraries expect time.Time, others expect Unix timestamp.
	Generate(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error)

	// Revoke invalidates a token (called during logout/refresh).
	// Implement this to store revoked token identifiers (e.g., jti) in database/Redis.
	// Return nil if revocation succeeds or if token doesn't need revocation.
	//
	// Note: claims is always passed as map[string]any for consistency.
	Revoke(ctx context.Context, claims map[string]any) error

	// IsRevoked checks if a token has been revoked by its JTI.
	// Return (true, nil) if token was revoked, (false, nil) if not revoked.
	// Return error if the check fails (e.g., database connection error).
	// Called for every authenticated request and during token refresh.
	//
	// Note: claims is always passed as map[string]any for consistency.
	IsRevoked(ctx context.Context, claims map[string]any) (bool, error)

	// Close releases resources associated with the store.
	// Returns an error if the close operation fails.
	Close() error
}

// AppliesTo reports whether JWT validation runs for path, honoring
// IncludedPaths and ExcludedPaths. It can be passed to
// openapi.Security.WithPathFilter so excluded routes are not documented as
// requiring authentication.
//
// In OpenAPI collection, path is the registered route pattern, which may
// contain parameters or wildcards (for example "/api/{version}/notes"), not a
// concrete request path. Prefix filters that cross a parameter need to account
// for the pattern, or those operations should set Endpoint.Security directly.
func (c Config) AppliesTo(path string) bool {
	return mwutil.ShouldProcessMiddleware(path, c.IncludedPaths, c.ExcludedPaths)
}

// Config configures JWT authentication middleware
type Config struct {
	// Extractor extracts the JWT token from the request.
	// Default: extracts from "Authorization: Bearer <token>" header, then checks CookieName
	Extractor func(r *http.Request) string

	// Cookie configures JWT cookie settings.
	// Used by SetCookie and DeleteCookie helpers.
	// Default: sensible defaults with HttpOnly, Secure, SameSite=Strict
	Cookie CookieConfig

	// CookieOnly makes the built-in token handlers deliver tokens only through
	// cookies. RefreshTokenHandler responds with 204 No Content instead of a
	// JSON body. Requires Cookie.Enabled; ignored otherwise.
	// Default: false
	CookieOnly bool

	// Store handles all token operations (validate, generate, revoke).
	// This is the PLUGGABLE INTERFACE - users implement this with their JWT library.
	// REQUIRED for authentication to work.
	Store Store

	// RequiredClaims are claims that MUST be present in the token.
	// Validation fails if any are missing.
	// Default: none
	RequiredClaims []string

	// ExcludedPaths are paths that skip JWT validation.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where JWT validation is explicitly applied.
	// If set, JWT validation will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, JWT validation applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// ExcludedMethods are HTTP methods that skip JWT validation.
	// Default: [] (OPTIONS is always excluded)
	ExcludedMethods []string

	// ErrorHandler is called when JWT validation fails.
	// Default: Returns 401/403 with RFC 9457 Problem Details
	ErrorHandler http.HandlerFunc

	// OnSuccess is called after successful validation (optional).
	// Use for audit logging, metrics, etc.
	OnSuccess func(r *http.Request, claims JWTClaims)

	// AccessTokenTTL is the time-to-live for access tokens.
	// Default: 15 minutes
	AccessTokenTTL time.Duration

	// RefreshTokenTTL is the time-to-live for refresh tokens.
	// Default: 7 days
	RefreshTokenTTL time.Duration
}

// CookieConfig configures JWT cookie settings
type CookieConfig struct {
	// Enabled enables cookie support in the middleware and handlers.
	// When enabled, the middleware can read tokens from cookies and handlers
	// will set/delete cookies automatically.
	// Default: false
	Enabled bool

	// Name is the cookie name for storing the JWT token.
	// Default: "jwt_token"
	Name string

	// Path is the cookie path.
	// Default: "/"
	Path string

	// Domain is the cookie domain.
	// Default: "" (current domain)
	Domain string

	// MaxAge is the cookie max age in seconds.
	// If 0, uses the token's expiration.
	// Default: 0
	MaxAge int

	// Secure indicates if the cookie should only be sent over HTTPS.
	// Default: true (recommended for production)
	// Use a pointer to distinguish between "not set" and "explicitly set to false".
	Secure *bool

	// HttpOnly indicates if the cookie should be inaccessible to JavaScript.
	// Default: true (highly recommended for security)
	// Use a pointer to distinguish between "not set" and "explicitly set to false".
	HttpOnly *bool

	// SameSite sets the SameSite attribute for the cookie.
	// Valid values: "Strict", "Lax", "None".
	// Default: "Strict"
	SameSite http.SameSite

	// RefreshPath is the path for the refresh token cookie.
	// The refresh token cookie will only be sent to requests matching this path prefix.
	// Use this to restrict the refresh token to only the refresh/logout endpoints.
	// Example: "/auth" will match "/auth/refresh" and "/auth/logout"
	// Default: "/auth"
	RefreshPath string

	// RefreshName is the cookie name for the refresh token.
	// Default: "refresh_token"
	RefreshName string
}

// DefaultCookieConfig provides sensible defaults for cookies
var DefaultCookieConfig = CookieConfig{
	Name:        "access_token",
	Path:        "/",
	Secure:      new(true),
	HttpOnly:    new(true),
	SameSite:    http.SameSiteStrictMode,
	RefreshPath: "/auth",
	RefreshName: "refresh_token",
}

// DefaultConfig provides sensible defaults
var DefaultConfig = Config{
	Extractor:       extractBearerToken,
	Cookie:          DefaultCookieConfig,
	ExcludedPaths:   []string{},
	IncludedPaths:   []string{},
	ExcludedMethods: []string{},
	RequiredClaims:  []string{},
	AccessTokenTTL:  15 * time.Minute,
	RefreshTokenTTL: 7 * 24 * time.Hour,
}

// JWTClaims represents validated JWT claims.
// This is intentionally an interface{} to allow any JWT library's claims type.
// Users type-assert to their library's claims type in handlers.
type JWTClaims any

// Standard JWT claim keys (RFC 7519)
const (
	JWTClaimSubject    = "sub"
	JWTClaimIssuer     = "iss"
	JWTClaimAudience   = "aud"
	JWTClaimExpiration = "exp"
	JWTClaimNotBefore  = "nbf"
	JWTClaimIssuedAt   = "iat"
	JWTClaimJWTID      = "jti"
	JWTClaimScope      = "scope"
	JWTClaimType       = "type"
)
