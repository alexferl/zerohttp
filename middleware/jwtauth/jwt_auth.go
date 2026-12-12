package jwtauth

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/log"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/problem"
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
	errMissingExpiration = &AuthError{
		Title:  "Missing Expiration",
		Status: http.StatusUnauthorized,
		Detail: "Token is missing a valid exp claim",
	}
	errMissingRequiredClaim = &AuthError{
		Title:  "Missing Required Claim",
		Status: http.StatusUnauthorized,
		Detail: "Token is missing a required claim",
	}
	errCrossSiteRequest = &AuthError{
		Title:  "Cross-Site Request Rejected",
		Status: http.StatusForbidden,
		Detail: "cookie-authenticated token requests must originate from the same site",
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
	errTokenRevokerNotConfigured = &AuthError{
		Title:  "Token Revocation Not Configured",
		Status: http.StatusInternalServerError,
		Detail: "Token revocation is not configured",
	}
	errRefreshClaimsFailed = &AuthError{
		Title:  "Refresh Claims Failed",
		Status: http.StatusInternalServerError,
		Detail: "failed to build refresh claims",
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
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("jwtauth.New", cfg); ok {
		c = user.withDefaults()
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
	validator := c.validator()
	revoker := c.revoker()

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

			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			if validator == nil {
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

			claims, err := validator.Validate(r.Context(), tokenString)
			if err != nil {
				reg.Counter("jwt_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleJWTError(w, r, errInvalidToken, errorHandler)
				return
			}

			// Normalize claims to a private map for consistent access. A nil or
			// non-map result is an unusable validator result, not a valid token.
			normalizedClaims := normalizeClaims(claims)
			if normalizedClaims == nil {
				reg.Counter("jwt_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleJWTError(w, r, errInvalidToken, errorHandler)
				return
			}

			_, hasExpiration := normalizedClaims[JWTClaimExpiration]
			expirationValid := !expirationFromClaims(normalizedClaims).IsZero()
			if (!hasExpiration && !c.AllowMissingExpiration) || (hasExpiration && !expirationValid) {
				reg.Counter("jwt_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleJWTError(w, r, errMissingExpiration, errorHandler)
				return
			}

			if revoker != nil {
				revoked, err := revoker.IsRevoked(r.Context(), deepCopyMap(normalizedClaims))
				if err != nil {
					log.FromContext(r.Context()).Error("JWT revocation check failed", "error", err)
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
			}

			if tokenType := getStringClaim(normalizedClaims, JWTClaimType); tokenType == TokenTypeRefresh {
				reg.Counter("jwt_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleJWTError(w, r, &AuthError{
					Title:  "Invalid Token Type",
					Status: http.StatusUnauthorized,
					Detail: "refresh token cannot be used for authentication",
				}, errorHandler)
				return
			}

			for _, claim := range c.RequiredClaims {
				if !hasClaim(normalizedClaims, claim) {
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
				onSuccess(r, deepCopyMap(normalizedClaims))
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
// Handles both map[string]any and HS256Claims types without copying.
func (j Claims) asMap() (map[string]any, bool) {
	return claimsToMap(j.claims)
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
			return append([]string(nil), v...)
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
	return expirationFromClaims(m)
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
			return append([]string(nil), v...)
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

// Raw returns the normalized claims map stored in the request context.
// It is safe to type assert the result to map[string]any.
func (j Claims) Raw() JWTClaims {
	return j.claims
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

	setJWTChallenge(w, jwtErr)

	if handler != nil {
		handler(w, r)
		return
	}
	defaultJWTErrorHandler(w, r)
}

// setJWTChallenge sets the RFC 6750 WWW-Authenticate header for authentication
// and authorization failures. A missing token gets a bare Bearer challenge;
// other 401 responses advertise invalid_token and 403 responses
// insufficient_scope.
func setJWTChallenge(w http.ResponseWriter, jwtErr *AuthError) {
	if jwtErr == nil {
		return
	}
	switch jwtErr.Status {
	case http.StatusUnauthorized:
		challenge := `Bearer error="invalid_token"`
		if jwtErr.Title == errMissingToken.Title {
			challenge = "Bearer"
		}
		w.Header().Set(httpx.HeaderWWWAuthenticate, challenge)
	case http.StatusForbidden:
		w.Header().Set(httpx.HeaderWWWAuthenticate, `Bearer error="insufficient_scope"`)
	}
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
	m, ok := claimsToMap(claims)
	if !ok {
		return false
	}
	_, ok = m[key]
	return ok
}

// claimsToMap converts claims to map[string]any without copying.
// It accepts map[string]any, HS256Claims, and other string-keyed map types via
// reflection. Nil claims, nil maps, and non-map values report false.
func claimsToMap(claims JWTClaims) (map[string]any, bool) {
	if claims == nil {
		return nil, false
	}
	switch c := claims.(type) {
	case map[string]any:
		if c == nil {
			return nil, false
		}
		return c, true
	case HS256Claims:
		if c == nil {
			return nil, false
		}
		return map[string]any(c), true
	default:
		// Try reflection for other map types (e.g., jwt.MapClaims)
		v := reflect.ValueOf(claims)
		if v.Kind() != reflect.Map || v.IsNil() || v.Type().Key().Kind() != reflect.String {
			return nil, false
		}
		m := make(map[string]any, v.Len())
		for _, key := range v.MapKeys() {
			m[key.String()] = v.MapIndex(key).Interface()
		}
		return m, true
	}
}

// normalizeClaims converts claims to a deep copy of map[string]any.
// Returns nil when claims are nil, a nil map, or not a string-keyed map.
func normalizeClaims(claims JWTClaims) map[string]any {
	m, ok := claimsToMap(claims)
	if !ok {
		return nil
	}
	return deepCopyMap(m)
}

// getStringClaim extracts a string claim from claims
func getStringClaim(claims JWTClaims, key string) string {
	m, ok := claimsToMap(claims)
	if !ok {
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

// getMapClaim extracts a value from any string-keyed map.
func getMapClaim(claims JWTClaims, key string) any {
	m, ok := claimsToMap(claims)
	if !ok {
		return nil
	}
	return m[key]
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
		newMap[k] = deepCopyValue(v)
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
		newSlice[i] = deepCopyValue(v)
	}
	return newSlice
}

// deepCopyValue copies maps, slices, and arrays, preserving their types.
// Scalar values are returned unchanged.
func deepCopyValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		return deepCopyMap(val)
	case []any:
		return deepCopySlice(val)
	case []string:
		return append([]string(nil), val...)
	default:
		return deepCopyReflectValue(v)
	}
}

func deepCopyReflectValue(v any) any {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return nil
	}
	return deepCopyReflect(rv).Interface()
}

func deepCopyReflect(rv reflect.Value) reflect.Value {
	switch rv.Kind() {
	case reflect.Interface:
		if rv.IsNil() {
			return rv
		}
		copied := deepCopyReflect(rv.Elem())
		out := reflect.New(rv.Type()).Elem()
		out.Set(copied)
		return out
	case reflect.Map:
		if rv.IsNil() {
			return rv
		}
		out := reflect.MakeMapWithSize(rv.Type(), rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			out.SetMapIndex(iter.Key(), deepCopyReflect(iter.Value()))
		}
		return out
	case reflect.Slice:
		if rv.IsNil() {
			return rv
		}
		out := reflect.MakeSlice(rv.Type(), rv.Len(), rv.Len())
		for i := 0; i < rv.Len(); i++ {
			out.Index(i).Set(deepCopyReflect(rv.Index(i)))
		}
		return out
	case reflect.Array:
		out := reflect.New(rv.Type()).Elem()
		for i := 0; i < rv.Len(); i++ {
			out.Index(i).Set(deepCopyReflect(rv.Index(i)))
		}
		return out
	default:
		return rv
	}
}
