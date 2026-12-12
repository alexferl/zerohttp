package jwtauth

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/log"
)

// maxTokenRequestBytes bounds the JSON body accepted by the token handlers.
// Refresh tokens are small; anything larger is a malformed or hostile request.
const maxTokenRequestBytes int64 = 64 << 10

// refreshTokenFromRequest reads the refresh token from the request body, or
// from the refresh cookie when cookies are enabled. It also reports whether
// the token came from the cookie, so callers can require a same-site request.
func refreshTokenFromRequest(w http.ResponseWriter, r *http.Request, cfg Config) (string, bool, error) {
	if r.Body != nil {
		var req struct {
			RefreshToken string `json:"refresh_token"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTokenRequestBytes))
		err := decoder.Decode(&req)
		if err == nil && req.RefreshToken != "" {
			return req.RefreshToken, false, nil
		}
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return "", false, maxBytesErr
		}
	}

	if cfg.Cookie.Enabled {
		name := cfg.Cookie.withDefaults().RefreshName
		if cookie, err := r.Cookie(name); err == nil && cookie.Value != "" {
			return cookie.Value, true, nil
		}
	}

	return "", false, nil
}

// sameSiteRequest reports whether a cookie-authenticated token request
// originates from the same site. Browsers send Sec-Fetch-Site or Origin on
// cross-site POSTs; when neither is present, older clients are allowed.
func sameSiteRequest(r *http.Request) bool {
	switch strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))) {
	case "cross-site":
		return false
	case "same-origin", "same-site", "none":
		return true
	}

	origin := r.Header.Get(httpx.HeaderOrigin)
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return normalizeHost(u.Host) == normalizeHost(r.Host)
}

// normalizeHost lowercases a host and drops a default HTTP or HTTPS port so
// the Origin header can be compared with the request Host.
func normalizeHost(hostport string) string {
	hostport = strings.ToLower(strings.TrimSpace(hostport))
	if host, port, err := net.SplitHostPort(hostport); err == nil {
		if port == "80" || port == "443" {
			return host
		}
		return net.JoinHostPort(host, port)
	}
	return strings.TrimSuffix(hostport, ".")
}

// setTokenResponseHeaders prevents caches from storing token responses.
func setTokenResponseHeaders(w http.ResponseWriter) {
	w.Header().Set(httpx.HeaderCacheControl, "no-store")
	w.Header().Set(httpx.HeaderPragma, "no-cache")
}

// handleTokenError renders a token handler error through the configured
// ErrorHandler, matching the middleware failure path.
func handleTokenError(w http.ResponseWriter, r *http.Request, cfg Config, jwtErr *AuthError) {
	handleJWTError(w, r, jwtErr, cfg.ErrorHandler)
}

// tokenHandlerRequest parses and validates the refresh token from the request
// body. Returns the claims if validation succeeds, or an error response if it
// fails. It does not consume the token; RefreshTokenHandler does that after
// minting the replacement pair.
func tokenHandlerRequest(w http.ResponseWriter, r *http.Request, cfg Config) (map[string]any, bool) {
	if r.Method != http.MethodPost {
		w.Header().Set(httpx.HeaderAllow, http.MethodPost)
		handleTokenError(w, r, cfg, &AuthError{
			Title:  "Method Not Allowed",
			Status: http.StatusMethodNotAllowed,
			Detail: "Method not allowed",
		})
		return nil, false
	}

	validator := cfg.validator()
	if validator == nil {
		handleTokenError(w, r, cfg, errTokenStoreNotConfigured)
		return nil, false
	}

	refreshToken, fromCookie, err := refreshTokenFromRequest(w, r, cfg)
	if err != nil {
		handleTokenError(w, r, cfg, &AuthError{
			Title:  "Request Body Too Large",
			Status: http.StatusRequestEntityTooLarge,
			Detail: "request body exceeds the token request limit",
		})
		return nil, false
	}
	if fromCookie && !sameSiteRequest(r) {
		handleTokenError(w, r, cfg, errCrossSiteRequest)
		return nil, false
	}
	if refreshToken == "" {
		handleTokenError(w, r, cfg, &AuthError{
			Title:  "Missing Refresh Token",
			Status: http.StatusUnprocessableEntity,
			Detail: "refresh_token is required",
		})
		return nil, false
	}

	claims, err := validator.Validate(r.Context(), refreshToken)
	if err != nil {
		handleTokenError(w, r, cfg, errInvalidToken)
		return nil, false
	}

	// Normalize claims to a private map for consistent access. A nil or
	// non-map result is unusable and must not authenticate.
	normalizedClaims := normalizeClaims(claims)
	if normalizedClaims == nil {
		handleTokenError(w, r, cfg, errInvalidToken)
		return nil, false
	}

	if expirationFromClaims(normalizedClaims).IsZero() {
		handleTokenError(w, r, cfg, errMissingExpiration)
		return nil, false
	}

	if tokenType := getStringClaim(normalizedClaims, JWTClaimType); tokenType != TokenTypeRefresh {
		handleTokenError(w, r, cfg, &AuthError{
			Title:  "Invalid Token Type",
			Status: http.StatusUnprocessableEntity,
			Detail: "Provided token is not a refresh token",
		})
		return nil, false
	}

	return normalizedClaims, true
}

// consumeRefreshToken atomically consumes the presented refresh token.
// Revokers that implement ConsumingStore use one atomic operation; others fall
// back to IsRevoked followed by Revoke.
func consumeRefreshToken(w http.ResponseWriter, r *http.Request, cfg Config, claims map[string]any) bool {
	revoker := cfg.revoker()
	if revoker == nil {
		handleTokenError(w, r, cfg, errTokenRevokerNotConfigured)
		return false
	}
	if consumer, ok := revoker.(ConsumingStore); ok {
		consumed, err := consumer.Consume(r.Context(), claims)
		if err != nil {
			if errors.Is(err, ErrTokenNotConsumable) {
				handleTokenError(w, r, cfg, &AuthError{
					Title:  "Invalid Refresh Token",
					Status: http.StatusUnprocessableEntity,
					Detail: "refresh token cannot be consumed",
				})
				return false
			}
			if errors.Is(err, ErrConsumeInProgress) {
				handleTokenError(w, r, cfg, errConsumeInProgress)
				return false
			}
			log.FromContext(r.Context()).Error("JWT token consumption failed", "error", err)
			handleTokenError(w, r, cfg, errConsumptionFailed)
			return false
		}
		if !consumed {
			handleTokenError(w, r, cfg, &AuthError{
				Title:  "Token Revoked",
				Status: http.StatusUnauthorized,
				Detail: "token has been revoked",
			})
			return false
		}
		return true
	}

	revoked, err := revoker.IsRevoked(r.Context(), deepCopyMap(claims))
	if err != nil {
		log.FromContext(r.Context()).Error("JWT revocation check failed", "error", err)
		handleTokenError(w, r, cfg, errRevocationCheckFailed)
		return false
	}
	if revoked {
		handleTokenError(w, r, cfg, &AuthError{
			Title:  "Token Revoked",
			Status: http.StatusUnauthorized,
			Detail: "token has been revoked",
		})
		return false
	}

	if err := revoker.Revoke(r.Context(), claims); err != nil {
		log.FromContext(r.Context()).Error("JWT token revocation failed", "error", err)
		handleTokenError(w, r, cfg, errRevocationFailed)
		return false
	}

	return true
}

// buildRefreshClaims returns the claims for a replacement token pair. The
// validated refresh claims are preserved by default. RefreshClaims, when set,
// replaces them with the hook's result. The pair always receives a fresh
// shared jti and fresh expiration fields.
func buildRefreshClaims(w http.ResponseWriter, r *http.Request, cfg Config, claims map[string]any) (map[string]any, bool) {
	nextClaims := deepCopyMap(claims)

	if cfg.RefreshClaims != nil {
		hooked, err := cfg.RefreshClaims(r.Context(), deepCopyMap(claims))
		if err != nil {
			log.FromContext(r.Context()).Error("JWT refresh claims hook failed", "error", err)
			handleTokenError(w, r, cfg, errRefreshClaimsFailed)
			return nil, false
		}
		nextClaims = normalizeClaims(hooked)
		if nextClaims == nil {
			log.FromContext(r.Context()).Error("JWT refresh claims hook returned unusable claims")
			handleTokenError(w, r, cfg, errRefreshClaimsFailed)
			return nil, false
		}
	}

	delete(nextClaims, JWTClaimType)
	delete(nextClaims, JWTClaimExpiration)
	delete(nextClaims, JWTClaimIssuedAt)
	delete(nextClaims, JWTClaimJWTID)

	jti, err := generateJTI()
	if err != nil {
		handleTokenError(w, r, cfg, errTokenGenerationFailed)
		return nil, false
	}
	nextClaims[JWTClaimJWTID] = jti

	return nextClaims, true
}

// RefreshTokenHandler returns an http.HandlerFunc that handles token refresh.
// Accepts: { "refresh_token": "..." } or reads from cookie if Cookie.Enabled is true.
// When Cookie.Enabled is true, the new pair is set as cookies. With CookieOnly
// enabled it responds with 204 No Content and no body; otherwise it returns
// { "access_token": "...", "refresh_token": "...", "token_type": "Bearer", "expires_in": 900 }.
// Users mount this at their chosen path: app.POST("/auth/refresh", jwtauth.RefreshTokenHandler(cfg))
func RefreshTokenHandler(cfg Config) http.HandlerFunc {
	validateTokenTTLs(cfg)
	return func(w http.ResponseWriter, r *http.Request) {
		claims, ok := tokenHandlerRequest(w, r, cfg)
		if !ok {
			return
		}

		generator := cfg.generator()
		if generator == nil {
			handleTokenError(w, r, cfg, errTokenGeneratorNotConfigured)
			return
		}
		revoker := cfg.revoker()
		if revoker == nil {
			handleTokenError(w, r, cfg, errTokenRevokerNotConfigured)
			return
		}

		// Advisory check: reject tokens already known to be revoked before
		// spending signing work on them. Consume after minting remains the
		// authoritative single-use check, so a failed read must not block
		// rotation for atomic stores.
		revoked, err := revoker.IsRevoked(r.Context(), deepCopyMap(claims))
		if err != nil {
			if _, atomic := revoker.(ConsumingStore); !atomic {
				log.FromContext(r.Context()).Error("JWT revocation check failed", "error", err)
				handleTokenError(w, r, cfg, errRevocationCheckFailed)
				return
			}
			log.FromContext(r.Context()).Warn("JWT revocation pre-check failed", "error", err)
		} else if revoked {
			handleTokenError(w, r, cfg, &AuthError{
				Title:  "Token Revoked",
				Status: http.StatusUnauthorized,
				Detail: "token has been revoked",
			})
			return
		}

		// Preserve application claims (roles, scopes, tenant, audience, and so
		// on) on refresh. Custom claim sources can replace them through the
		// RefreshClaims hook. The pair gets a fresh shared jti and fresh
		// expiration, so revoking either token revokes both.
		pairClaims, ok := buildRefreshClaims(w, r, cfg, claims)
		if !ok {
			return
		}

		accessToken, refreshToken, err := GenerateTokenPair(r, pairClaims, cfg)
		if err != nil {
			handleTokenError(w, r, cfg, errTokenGeneratorNotConfigured)
			return
		}

		// Consume only after the replacement pair exists, so a transient
		// generation failure does not retire the caller's only refresh token.
		// The generated pair is discarded if consumption fails.
		if !consumeRefreshToken(w, r, cfg, claims) {
			return
		}

		expiresIn := cfg.AccessTokenTTL
		if expiresIn == 0 {
			expiresIn = DefaultConfig().AccessTokenTTL
		}

		// Set both cookies if enabled. The helpers honor Cookie.MaxAge and
		// apply the documented Secure, HttpOnly, and SameSite defaults.
		if cfg.Cookie.Enabled {
			SetCookie(w, accessToken, cfg)
			SetRefreshCookie(w, refreshToken, cfg)
		}

		// Cookie-only mode keeps the tokens out of the response body, where
		// JavaScript could read them. It is only meaningful with cookies on.
		if cfg.Cookie.Enabled && cfg.CookieOnly {
			setTokenResponseHeaders(w)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		setTokenResponseHeaders(w)
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  accessToken,
			"refresh_token": refreshToken,
			"token_type":    httpx.AuthSchemeBearer,
			"expires_in":    int(expiresIn.Seconds()),
		})
	}
}

// LogoutTokenHandler returns an http.HandlerFunc that handles token revocation (logout).
// Accepts: { "refresh_token": "..." } or reads from cookie if Cookie.Enabled is true.
// Logout is idempotent for a presented token: an invalid, expired, or already
// revoked refresh token still clears both auth cookies and returns 204.
// A request with no refresh token returns 204 without modifying cookies, so an
// unauthenticated cross-site request cannot force a logout. Mount the handler
// behind CSRF protection when cookies are enabled.
// Users mount this at their chosen path: app.POST("/auth/logout", jwtauth.LogoutTokenHandler(cfg))
// Requires Store to be configured in Config.
func LogoutTokenHandler(cfg Config) http.HandlerFunc {
	validateTokenTTLs(cfg)
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set(httpx.HeaderAllow, http.MethodPost)
			handleTokenError(w, r, cfg, &AuthError{
				Title:  "Method Not Allowed",
				Status: http.StatusMethodNotAllowed,
				Detail: "Method not allowed",
			})
			return
		}

		validator := cfg.validator()
		revoker := cfg.revoker()
		if validator == nil {
			handleTokenError(w, r, cfg, errTokenStoreNotConfigured)
			return
		}
		if revoker == nil {
			handleTokenError(w, r, cfg, errTokenRevokerNotConfigured)
			return
		}

		token, fromCookie, err := refreshTokenFromRequest(w, r, cfg)
		if err != nil {
			handleTokenError(w, r, cfg, &AuthError{
				Title:  "Request Body Too Large",
				Status: http.StatusRequestEntityTooLarge,
				Detail: "request body exceeds the token request limit",
			})
			return
		}
		if fromCookie && !sameSiteRequest(r) {
			handleTokenError(w, r, cfg, errCrossSiteRequest)
			return
		}
		if token == "" {
			// Do not clear cookies here: without a token this may be a
			// cross-site request. A real client with stale cookies presents
			// the refresh token below.
			w.WriteHeader(http.StatusNoContent)
			return
		}

		claims, err := validator.Validate(r.Context(), token)
		if err != nil {
			clearAuthCookies(w, cfg)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		normalizedClaims := normalizeClaims(claims)
		if normalizedClaims == nil ||
			getStringClaim(normalizedClaims, JWTClaimType) != TokenTypeRefresh {
			clearAuthCookies(w, cfg)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		// Atomic stores consume the token, which also covers the
		// already-revoked case. Either result clears the cookies.
		if consumer, ok := revoker.(ConsumingStore); ok {
			if _, err := consumer.Consume(r.Context(), normalizedClaims); err != nil {
				if errors.Is(err, ErrTokenNotConsumable) {
					// The token cannot be consumed, but Revoke may still be
					// able to record it. Do not report success on failure.
					if revErr := revoker.Revoke(r.Context(), normalizedClaims); revErr != nil {
						log.FromContext(r.Context()).Error("JWT token revocation failed", "error", revErr)
						handleTokenError(w, r, cfg, errRevocationFailed)
						return
					}
					clearAuthCookies(w, cfg)
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if errors.Is(err, ErrConsumeInProgress) {
					handleTokenError(w, r, cfg, errConsumeInProgress)
					return
				}
				log.FromContext(r.Context()).Error("JWT token consumption failed", "error", err)
				handleTokenError(w, r, cfg, errConsumptionFailed)
				return
			}
			clearAuthCookies(w, cfg)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		revoked, err := revoker.IsRevoked(r.Context(), normalizedClaims)
		if err != nil {
			log.FromContext(r.Context()).Error("JWT revocation check failed", "error", err)
			handleTokenError(w, r, cfg, errRevocationCheckFailed)
			return
		}
		if revoked {
			clearAuthCookies(w, cfg)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if err := revoker.Revoke(r.Context(), normalizedClaims); err != nil {
			// Leave cookies in place so the client can retry logout.
			log.FromContext(r.Context()).Error("JWT token revocation failed", "error", err)
			handleTokenError(w, r, cfg, errRevocationFailed)
			return
		}

		clearAuthCookies(w, cfg)
		w.WriteHeader(http.StatusNoContent)
	}
}

// clearAuthCookies deletes both auth cookies when cookie authentication is
// enabled. It is a no-op otherwise.
func clearAuthCookies(w http.ResponseWriter, cfg Config) {
	if !cfg.Cookie.Enabled {
		return
	}
	DeleteCookie(w, cfg)
	DeleteRefreshCookie(w, cfg)
}
