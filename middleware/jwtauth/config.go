package jwtauth

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
)

// validateTokenTTLs rejects configurations where a refresh token can expire
// before the access token that shares its jti. Logout revokes with the refresh
// claims, so a shorter refresh TTL would leave the access token valid.
func validateTokenTTLs(c Config) {
	accessTTL := c.AccessTokenTTL
	if accessTTL == 0 {
		accessTTL = DefaultConfig().AccessTokenTTL
	}
	refreshTTL := c.RefreshTokenTTL
	if refreshTTL == 0 {
		refreshTTL = DefaultConfig().RefreshTokenTTL
	}
	if refreshTTL < accessTTL {
		panic(fmt.Sprintf(
			"jwtauth: RefreshTokenTTL (%s) must be greater than or equal to AccessTokenTTL (%s)",
			refreshTTL, accessTTL,
		))
	}
}

// TokenType indicates the type of token being generated
type TokenType int

const (
	AccessToken TokenType = iota
	RefreshToken
)

const (
	TokenTypeRefresh = "refresh"
)

// Validator validates and parses JWT tokens.
type Validator interface {
	// Validate parses and validates a JWT token, returning the claims.
	// Returns (claims, nil) on valid token, (nil, error) on invalid.
	// A nil claims value with a nil error is treated as invalid.
	//
	// RECOMMENDED: Return map[string]any for best performance and compatibility.
	// The middleware normalizes any returned string-keyed map to map[string]any.
	Validate(ctx context.Context, token string) (JWTClaims, error)
}

// Generator creates signed JWT tokens.
type Generator interface {
	// Generate creates a new signed JWT token for the given claims.
	// Used for access tokens and refresh tokens.
	//
	// The implementation must add the exp claim from ttl, or preserve an exp
	// claim already present in claims, and return an error when it cannot.
	// The TTL is provided so implementations can choose the representation
	// their JWT library expects.
	Generate(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error)
}

// Revoker records and checks token revocation.
type Revoker interface {
	// Revoke invalidates a token (called during logout and refresh for stores
	// that do not implement ConsumingStore).
	// Implement this to store revoked token identifiers (e.g., jti) in database/Redis.
	// Return nil if revocation succeeds or if token doesn't need revocation.
	// When access and refresh tokens share a jti, pass the longest-lived
	// token's claims so the revocation marker does not expire before the other.
	//
	// Note: claims is always passed as map[string]any for consistency.
	Revoke(ctx context.Context, claims map[string]any) error

	// IsRevoked checks if a token has been revoked by its JTI.
	// Return (true, nil) if token was revoked, (false, nil) if not revoked.
	// Return error if the check fails (e.g., database connection error).
	// Called for every authenticated request, and during logout and refresh for
	// stores that do not implement ConsumingStore.
	//
	// Note: claims is always passed as map[string]any for consistency.
	IsRevoked(ctx context.Context, claims map[string]any) (bool, error)
}

// Store combines validation, generation, and revocation. It is a convenience
// for implementations that support all three. Implement only Validator,
// Generator, or Revoker when an application needs a subset.
//
// The middleware does not close stores. Close the underlying resources
// yourself when the application shuts down.
type Store interface {
	Validator
	Generator
	Revoker
}

// ConsumingStore is an optional extension to Revoker for stores that can
// atomically revoke a refresh token.
//
// RefreshTokenHandler uses Consume instead of IsRevoked followed by Revoke
// when the configured Revoker implements this interface. Consume must check
// and revoke in one atomic operation and return true only for the caller that
// performed the revocation. This makes refresh token rotation single-use even
// when concurrent requests present the same token.
//
// Revokers that cannot provide an atomic operation may omit this interface. The
// handler then falls back to IsRevoked and Revoke, which is not safe when
// concurrent refreshes or multiple instances share a refresh token.
//
// Wrappers and decorators around a ConsumingStore must forward Consume
// explicitly. Embedding only Revoker hides the method and silently selects the
// fallback.
type ConsumingStore interface {
	Revoker

	// Consume atomically revokes the token identified by claims and reports
	// whether this caller performed the revocation. It returns false when the
	// token was already revoked.
	//
	// Return ErrTokenNotConsumable when the claims lack the identifier or
	// expiration needed to enforce single-use. Do not use an empty identifier
	// as a shared key.
	//
	// Note: claims is always passed as map[string]any for consistency.
	Consume(ctx context.Context, claims map[string]any) (bool, error)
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

	// Validator validates tokens for the middleware and token handlers.
	// Required for authentication. When nil, Store is used if set. New panics
	// when neither is set.
	Validator Validator

	// Generator issues tokens for GenerateAccessToken, GenerateRefreshToken,
	// and RefreshTokenHandler. When nil, Store is used if set.
	Generator Generator

	// Revoker records and checks revocation. Optional for middleware-only
	// authentication. RefreshTokenHandler and LogoutTokenHandler require it.
	// When nil, Store is used if set.
	Revoker Revoker

	// Store provides validation, generation, and revocation through one value.
	// The narrower Validator, Generator, and Revoker fields take precedence
	// when set.
	Store Store

	// AllowMissingExpiration allows tokens without an exp claim. Tokens with a
	// present but malformed exp claim are still rejected.
	// Default: false. Tokens must expire unless this is explicitly enabled.
	// The built-in HS256 store always requires exp regardless of this setting.
	AllowMissingExpiration bool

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

	// ErrorHandler is called when JWT validation fails. The failure is
	// available through [GetError], and the RFC 6750 challenge is set before
	// the handler is called.
	// Default: Returns 401/403 with RFC 9457 Problem Details
	ErrorHandler http.HandlerFunc

	// OnSuccess is called after successful validation (optional).
	// Use for audit logging, metrics, etc. The validated claims and raw token
	// are already available through [GetClaims] and [GetToken] on the request
	// passed to the callback.
	OnSuccess func(r *http.Request, claims JWTClaims)

	// RefreshClaims builds the claims for the replacement token pair issued by
	// RefreshTokenHandler. It receives a deep copy of the validated refresh
	// token claims and may return a modified copy. When nil, all validated
	// claims are preserved except type, exp, iat, and jti, which are replaced.
	// Return an error to abort the refresh without consuming the refresh token.
	RefreshClaims func(ctx context.Context, claims map[string]any) (map[string]any, error)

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

// DefaultCookieConfig returns sensible defaults for cookies
func DefaultCookieConfig() CookieConfig {
	return CookieConfig{
		Name:        "access_token",
		Path:        "/",
		Secure:      new(true),
		HttpOnly:    new(true),
		SameSite:    http.SameSiteStrictMode,
		RefreshPath: "/auth",
		RefreshName: "refresh_token",
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c CookieConfig) withDefaults() CookieConfig {
	d := DefaultCookieConfig()
	if c.Enabled {
		d.Enabled = true
	}
	if c.Name != "" {
		d.Name = c.Name
	}
	if c.Path != "" {
		d.Path = c.Path
	}
	if c.Domain != "" {
		d.Domain = c.Domain
	}
	if c.MaxAge != 0 {
		d.MaxAge = c.MaxAge
	}
	if c.Secure != nil {
		d.Secure = zconfig.ClonePtr(c.Secure)
	}
	if c.HttpOnly != nil {
		d.HttpOnly = zconfig.ClonePtr(c.HttpOnly)
	}
	if c.SameSite != 0 {
		d.SameSite = c.SameSite
	}
	if c.RefreshPath != "" {
		d.RefreshPath = c.RefreshPath
	}
	if c.RefreshName != "" {
		d.RefreshName = c.RefreshName
	}
	return d
}

// DefaultConfig returns sensible defaults
func DefaultConfig() Config {
	return Config{
		Extractor:       extractBearerToken,
		Cookie:          DefaultCookieConfig(),
		ExcludedPaths:   []string{},
		IncludedPaths:   []string{},
		ExcludedMethods: []string{},
		RequiredClaims:  []string{},
		AccessTokenTTL:  15 * time.Minute,
		RefreshTokenTTL: 7 * 24 * time.Hour,
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Extractor != nil {
		d.Extractor = c.Extractor
	}
	d.Cookie = c.Cookie.withDefaults()
	if c.CookieOnly {
		d.CookieOnly = true
	}
	if c.Validator != nil {
		d.Validator = c.Validator
	}
	if c.Generator != nil {
		d.Generator = c.Generator
	}
	if c.Revoker != nil {
		d.Revoker = c.Revoker
	}
	if c.Store != nil {
		d.Store = c.Store
	}
	if c.AllowMissingExpiration {
		d.AllowMissingExpiration = true
	}
	if c.RequiredClaims != nil {
		d.RequiredClaims = slices.Clone(c.RequiredClaims)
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
	if c.ErrorHandler != nil {
		d.ErrorHandler = c.ErrorHandler
	}
	if c.OnSuccess != nil {
		d.OnSuccess = c.OnSuccess
	}
	if c.RefreshClaims != nil {
		d.RefreshClaims = c.RefreshClaims
	}
	if c.AccessTokenTTL != 0 {
		d.AccessTokenTTL = c.AccessTokenTTL
	}
	if c.RefreshTokenTTL != 0 {
		d.RefreshTokenTTL = c.RefreshTokenTTL
	}
	return d
}

// validator returns the configured narrow validator, falling back to Store.
func (c Config) validator() Validator {
	if c.Validator != nil {
		return c.Validator
	}
	return c.Store
}

// generator returns the configured narrow generator, falling back to Store.
func (c Config) generator() Generator {
	if c.Generator != nil {
		return c.Generator
	}
	return c.Store
}

// revoker returns the configured narrow revoker, falling back to Store.
func (c Config) revoker() Revoker {
	if c.Revoker != nil {
		return c.Revoker
	}
	return c.Store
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
