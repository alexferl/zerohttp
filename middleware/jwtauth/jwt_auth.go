package jwtauth

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	zconfig "github.com/alexferl/zerohttp/internal/config"
	"github.com/alexferl/zerohttp/internal/mwutil"
	"github.com/alexferl/zerohttp/internal/problem"
	"github.com/alexferl/zerohttp/log"
	"github.com/alexferl/zerohttp/metrics"
)

type (
	claimsContextKey struct{}
	errorContextKey  struct{}
	tokenContextKey  struct{}
)

var (
	// ClaimsContextKey holds the validated JWT claims
	ClaimsContextKey = claimsContextKey{}
	// ErrorContextKey holds the JWT validation error
	ErrorContextKey = errorContextKey{}
	// TokenContextKey holds the raw token string
	TokenContextKey = tokenContextKey{}
)

// AuthError represents a JWT authentication error with RFC 9457 Problem Details
type AuthError struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail"`
}

// Error implements the error interface
func (e *AuthError) Error() string {
	return e.Detail
}

// Common JWT auth errors
var (
	errMissingToken = &AuthError{
		Title:  "Missing Authorization Token",
		Status: http.StatusUnauthorized,
		Detail: "Request is missing the Authorization header with Bearer token",
	}
	errInvalidToken = &AuthError{
		Title:  "Invalid Token",
		Status: http.StatusUnauthorized,
		Detail: "The provided token is invalid or has expired",
	}
	errMissingRequiredClaim = &AuthError{
		Title:  "Missing Required Claim",
		Status: http.StatusForbidden,
		Detail: "Token is missing a required claim",
	}
	errTokenGeneratorNotConfigured = &AuthError{
		Title:  "Token Generator Not Configured",
		Status: http.StatusInternalServerError,
		Detail: "Token generation is not configured",
	}
	errTokenStoreNotConfigured = &AuthError{
		Title:  "Token Store Not Configured",
		Status: http.StatusUnauthorized,
		Detail: "JWT authentication is not properly configured",
	}
	errTokenGenerationFailed = &AuthError{
		Title:  "Token Generation Failed",
		Status: http.StatusInternalServerError,
		Detail: "failed to generate token",
	}
	errRevocationCheckFailed = &AuthError{
		Title:  "Token Revocation Check Failed",
		Status: http.StatusInternalServerError,
		Detail: "token revocation check failed",
	}
	errRevocationFailed = &AuthError{
		Title:  "Token Revocation Failed",
		Status: http.StatusInternalServerError,
		Detail: "token revocation failed",
	}
	errConsumptionFailed = &AuthError{
		Title:  "Token Consumption Failed",
		Status: http.StatusInternalServerError,
		Detail: "token consumption failed",
	}
	errConsumeInProgress = &AuthError{
		Title:  "Refresh In Progress",
		Status: http.StatusConflict,
		Detail: "another token refresh is in progress",
	}
)

// New creates a JWT authentication middleware with the provided configuration
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig
	if len(cfg) > 0 {
		zconfig.Merge(&c, cfg[0])
	}

	if c.Extractor == nil {
		c.Extractor = extractBearerToken
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "JWTAuth")

	errorHandler := c.ErrorHandler
	if errorHandler == nil {
		errorHandler = defaultJWTErrorHandler
	}

	onSuccess := c.OnSuccess

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			if r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}

			if slices.Contains(c.ExcludedMethods, r.Method) {
				next.ServeHTTP(w, r)
				return
			}

			if !mwutil.ShouldProcessMiddleware(mwutil.OriginalPath(r), c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			if c.Store == nil {
				reg.Counter("jwt_auth_requests_total", "result").WithLabelValues("not_configured").Inc()
				handleJWTError(w, r, errTokenStoreNotConfigured, errorHandler)
				return
			}

			tokenString := c.Extractor(r)
			if tokenString == "" {
				reg.Counter("jwt_auth_requests_total", "result").WithLabelValues("missing").Inc()
				handleJWTError(w, r, errMissingToken, errorHandler)
				return
			}

			claims, err := c.Store.Validate(r.Context(), tokenString)
			if err != nil {
				reg.Counter("jwt_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleJWTError(w, r, errInvalidToken, errorHandler)
				return
			}

			// Normalize claims to map[string]any for consistent access
			normalizedClaims := normalizeClaims(claims)

			revoked, err := c.Store.IsRevoked(r.Context(), normalizedClaims)
			if err != nil {
				log.GetGlobalLogger().Error("JWT revocation check failed", log.E(err))
				reg.Counter("jwt_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleJWTError(w, r, &AuthError{
					Title:  "Token Revocation Check Failed",
					Status: http.StatusInternalServerError,
					Detail: "token revocation check failed",
				}, errorHandler)
				return
			}
			if revoked {
				reg.Counter("jwt_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleJWTError(w, r, &AuthError{
					Title:  "Token Revoked",
					Status: http.StatusUnauthorized,
					Detail: "token has been revoked",
				}, errorHandler)
				return
			}

			if tokenType := getStringClaim(claims, JWTClaimType); tokenType == TokenTypeRefresh {
				reg.Counter("jwt_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleJWTError(w, r, &AuthError{
					Title:  "Invalid Token Type",
					Status: http.StatusUnauthorized,
					Detail: "refresh token cannot be used for authentication",
				}, errorHandler)
				return
			}

			for _, claim := range c.RequiredClaims {
				if !hasClaim(claims, claim) {
					reg.Counter("jwt_auth_requests_total", "result").WithLabelValues("invalid").Inc()
					handleJWTError(w, r, &AuthError{
						Type:   errMissingRequiredClaim.Type,
						Title:  errMissingRequiredClaim.Title,
						Status: errMissingRequiredClaim.Status,
						Detail: "Token is missing required claim: " + claim,
					}, errorHandler)
					return
				}
			}

			reg.Counter("jwt_auth_requests_total", "result").WithLabelValues("valid").Inc()

			if onSuccess != nil {
				onSuccess(r, normalizedClaims)
			}

			ctx := r.Context()
			ctx = context.WithValue(ctx, ClaimsContextKey, normalizedClaims)
			ctx = context.WithValue(ctx, TokenContextKey, tokenString)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// GetToken retrieves the raw JWT token string from the request context.
func GetToken(r *http.Request) string {
	if token, ok := r.Context().Value(TokenContextKey).(string); ok {
		return token
	}
	return ""
}

// GetError retrieves the JWT authentication error from the request context.
func GetError(r *http.Request) *AuthError {
	if err, ok := r.Context().Value(ErrorContextKey).(error); ok {
		if jwtErr, ok := errors.AsType[*AuthError](err); ok {
			return jwtErr
		}
	}
	return nil
}

// Claims wraps Claims to provide convenient accessor methods.
// Use GetClaims(r) to get claims from a request.
//
// Example:
//
//	claims := jwtauth.GetClaims(r)
//	subject := claims.Subject()
//	scopes := claims.Scopes()
type Claims struct {
	claims JWTClaims
}

// GetClaims retrieves JWT claims from the request and returns a Claims wrapper.
// This is the primary way to access JWT claims in handlers.
//
// Example:
//
//	claims := jwtauth.GetClaims(r)
//	subject := claims.Subject()
//	if claims.HasScope("admin") { ... }
func GetClaims(r *http.Request) Claims {
	if claims, ok := r.Context().Value(ClaimsContextKey).(JWTClaims); ok {
		return Claims{claims: claims}
	}
	return Claims{}
}

// asMap normalizes claims to map[string]any for consistent access.
// Handles both map[string]any and HS256Claims types.
func (j Claims) asMap() (map[string]any, bool) {
	m := normalizeClaims(j.claims)
	return m, m != nil
}

// Subject returns the 'sub' claim.
func (j Claims) Subject() string {
	return getStringClaim(j.claims, JWTClaimSubject)
}

// Issuer returns the 'iss' claim.
func (j Claims) Issuer() string {
	return getStringClaim(j.claims, JWTClaimIssuer)
}

// Audience returns the 'aud' claim as a string slice.
// Returns all audiences if 'aud' is an array, or a single-element slice if it's a string.
func (j Claims) Audience() []string {
	m, ok := j.asMap()
	if !ok {
		return nil
	}

	if aud, ok := m[JWTClaimAudience]; ok {
		switch v := aud.(type) {
		case string:
			return []string{v}
		case []string:
			return v
		case []any:
			audiences := make([]string, 0, len(v))
			for _, a := range v {
				if s, ok := a.(string); ok {
					audiences = append(audiences, s)
				}
			}
			return audiences
		}
	}
	return nil
}

// HasAudience checks if the token has a specific audience.
func (j Claims) HasAudience(audience string) bool {
	return slices.Contains(j.Audience(), audience)
}

// JTI returns the 'jti' claim (JWT ID).
func (j Claims) JTI() string {
	return getStringClaim(j.claims, JWTClaimJWTID)
}

// Expiration returns the 'exp' claim as time.Time.
func (j Claims) Expiration() time.Time {
	m, ok := j.asMap()
	if !ok {
		return time.Time{}
	}

	if exp, ok := m[JWTClaimExpiration]; ok {
		switch v := exp.(type) {
		case float64:
			return time.Unix(int64(v), 0)
		case int64:
			return time.Unix(v, 0)
		}
	}
	return time.Time{}
}

// Scopes returns the 'scope' claim as a string slice.
func (j Claims) Scopes() []string {
	m, ok := j.asMap()
	if !ok {
		return nil
	}

	if scope, ok := m[JWTClaimScope]; ok {
		switch v := scope.(type) {
		case string:
			return strings.Fields(v)
		case []string:
			return v
		case []any:
			scopes := make([]string, 0, len(v))
			for _, s := range v {
				if str, ok := s.(string); ok {
					scopes = append(scopes, str)
				}
			}
			return scopes
		}
	}
	return nil
}

// HasScope checks if the token has a specific scope.
func (j Claims) HasScope(scope string) bool {
	return slices.Contains(j.Scopes(), scope)
}

// Raw returns the underlying claims.
// Use this for type assertion with third-party JWT libraries.
//
// Example with lestrrat-go/jwx:
//
//	token := jwtauth.GetClaims(r).Raw().(jwt.Token)
//	subject := token.Subject()
func (j Claims) Raw() JWTClaims {
	return j.claims
}

// writeJWTError writes a AuthError response
func writeJWTError(w http.ResponseWriter, r *http.Request, jwtErr *AuthError) {
	detail := problem.NewDetail(jwtErr.Status, jwtErr.Detail)
	detail.Type = jwtErr.Type
	detail.Title = jwtErr.Title
	_ = detail.RenderAuto(w, r)
}

// extractBearerToken extracts the JWT token from the Authorization header
func extractBearerToken(r *http.Request) string {
	auth := r.Header.Get(httpx.HeaderAuthorization)
	if auth == "" {
		return ""
	}

	const prefix = httpx.AuthSchemeBearer + " "
	if !strings.HasPrefix(auth, prefix) {
		return ""
	}

	return strings.TrimSpace(auth[len(prefix):])
}

// handleJWTError sends an error response
func handleJWTError(w http.ResponseWriter, r *http.Request, jwtErr *AuthError, handler http.HandlerFunc) {
	// Add error to context so custom handlers can access it
	ctx := context.WithValue(r.Context(), ErrorContextKey, jwtErr)
	r = r.WithContext(ctx)

	if handler != nil {
		handler(w, r)
		return
	}
	defaultJWTErrorHandler(w, r)
}

// defaultJWTErrorHandler is the default error handler
func defaultJWTErrorHandler(w http.ResponseWriter, r *http.Request) {
	jwtErr := GetError(r)
	if jwtErr == nil {
		jwtErr = errInvalidToken
	}

	detail := problem.NewDetail(jwtErr.Status, jwtErr.Detail)
	detail.Type = jwtErr.Type
	detail.Title = jwtErr.Title
	_ = detail.RenderAuto(w, r)
}

// hasClaim checks if a claim exists in the claims
func hasClaim(claims JWTClaims, key string) bool {
	switch c := claims.(type) {
	case map[string]any:
		_, ok := c[key]
		return ok
	case HS256Claims:
		_, ok := c[key]
		return ok
	default:
		// Handle other map types (e.g., jwt.MapClaims from golang-jwt)
		return getMapClaim(c, key) != nil
	}
}

// normalizeClaims converts claims to map[string]any for consistent access.
// Handles map[string]any, HS256Claims, and other map types via reflection.
// Always returns a usable map (never nil) - converts non-map types to map with "_raw" key.
func normalizeClaims(claims JWTClaims) map[string]any {
	if claims == nil {
		return nil
	}
	switch c := claims.(type) {
	case map[string]any:
		return c
	case HS256Claims:
		return c
	default:
		// Try reflection for other map types (e.g., jwt.MapClaims)
		v := reflect.ValueOf(claims)
		if v.Kind() == reflect.Map && v.Type().Key().Kind() == reflect.String {
			m := make(map[string]any, v.Len())
			for _, key := range v.MapKeys() {
				m[key.String()] = v.MapIndex(key).Interface()
			}
			return m
		}
		// Last resort: wrap in a map
		return map[string]any{"_raw": claims}
	}
}

// getStringClaim extracts a string claim from claims
func getStringClaim(claims JWTClaims, key string) string {
	m := normalizeClaims(claims)
	if m == nil {
		return ""
	}
	if v, ok := m[key]; ok {
		switch s := v.(type) {
		case string:
			return s
		case []string:
			if len(s) > 0 {
				return s[0]
			}
		case []any:
			if len(s) > 0 {
				if str, ok := s[0].(string); ok {
					return str
				}
			}
		}
	}
	return ""
}

// getMapClaim extracts a value from any map-like type using reflection
func getMapClaim(claims JWTClaims, key string) any {
	if claims == nil {
		return nil
	}
	switch m := claims.(type) {
	case map[string]any:
		return m[key]
	default:
		v := reflect.ValueOf(claims)
		if v.Kind() == reflect.Map && v.Type().Key().Kind() == reflect.String {
			mapKey := reflect.ValueOf(key).Convert(v.Type().Key())
			val := v.MapIndex(mapKey)
			if val.IsValid() {
				return val.Interface()
			}
		}
		return nil
	}
}

// extractStringValue converts a value to string
func extractStringValue(v any) string {
	if v == nil {
		return ""
	}
	switch s := v.(type) {
	case string:
		return s
	case []string:
		if len(s) > 0 {
			return s[0]
		}
	case []any:
		if len(s) > 0 {
			if str, ok := s[0].(string); ok {
				return str
			}
		}
	}
	return ""
}

// deepCopyMap creates a deep copy of a map[string]any
func deepCopyMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	newMap := make(map[string]any, len(m))
	for k, v := range m {
		switch val := v.(type) {
		case map[string]any:
			newMap[k] = deepCopyMap(val)
		case []any:
			newMap[k] = deepCopySlice(val)
		default:
			newMap[k] = v
		}
	}
	return newMap
}

// deepCopySlice creates a deep copy of a []any
func deepCopySlice(s []any) []any {
	if s == nil {
		return nil
	}
	newSlice := make([]any, len(s))
	for i, v := range s {
		switch val := v.(type) {
		case map[string]any:
			newSlice[i] = deepCopyMap(val)
		case []any:
			newSlice[i] = deepCopySlice(val)
		default:
			newSlice[i] = v
		}
	}
	return newSlice
}

// extractSubject extracts the subject (sub) claim from claims
// Used during token refresh to identify the user for fetching fresh claims from database
func extractSubject(claims JWTClaims) string {
	return getStringClaim(claims, JWTClaimSubject)
}
