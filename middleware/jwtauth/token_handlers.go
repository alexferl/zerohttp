package jwtauth

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/alexferl/zerohttp/httpx"
	zconfig "github.com/alexferl/zerohttp/internal/config"
	"github.com/alexferl/zerohttp/internal/problem"
	"github.com/alexferl/zerohttp/log"
)

// refreshTokenFromRequest reads the refresh token from the request body, or
// from the refresh cookie when cookies are enabled.
func refreshTokenFromRequest(r *http.Request, cfg Config) string {
	if r.Body != nil {
		var req struct {
			RefreshToken string `json:"refresh_token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err == nil && req.RefreshToken != "" {
			return req.RefreshToken
		}
	}

	if cfg.Cookie.Enabled {
		name := cfg.Cookie.RefreshName
		if name == "" {
			name = DefaultCookieConfig.RefreshName
		}
		if cookie, err := r.Cookie(name); err == nil && cookie.Value != "" {
			return cookie.Value
		}
	}

	return ""
}

// tokenHandlerRequest parses and validates the refresh token from the request
// body. Returns the claims if validation succeeds, or an error response if it
// fails. It does not consume the token; RefreshTokenHandler does that after
// minting the replacement pair.
func tokenHandlerRequest(w http.ResponseWriter, r *http.Request, cfg Config) (map[string]any, bool) {
	if r.Method != http.MethodPost {
		detail := problem.NewDetail(http.StatusMethodNotAllowed, "Method not allowed")
		_ = detail.RenderAuto(w, r)
		return nil, false
	}

	if cfg.Store == nil {
		writeJWTError(w, r, errTokenStoreNotConfigured)
		return nil, false
	}

	refreshToken := refreshTokenFromRequest(r, cfg)
	if refreshToken == "" {
		writeJWTError(w, r, &AuthError{
			Title:  "Missing Refresh Token",
			Status: http.StatusUnprocessableEntity,
			Detail: "refresh_token is required",
		})
		return nil, false
	}

	claims, err := cfg.Store.Validate(r.Context(), refreshToken)
	if err != nil {
		writeJWTError(w, r, errInvalidToken)
		return nil, false
	}

	// Normalize claims to map[string]any for consistent access
	normalizedClaims := normalizeClaims(claims)

	if tokenType := getStringClaim(normalizedClaims, JWTClaimType); tokenType != TokenTypeRefresh {
		writeJWTError(w, r, &AuthError{
			Title:  "Invalid Token Type",
			Status: http.StatusUnprocessableEntity,
			Detail: "Provided token is not a refresh token",
		})
		return nil, false
	}

	return normalizedClaims, true
}

// consumeRefreshToken atomically consumes the presented refresh token. Stores
// that implement ConsumingStore use one atomic operation; older stores fall
// back to IsRevoked followed by Revoke.
func consumeRefreshToken(w http.ResponseWriter, r *http.Request, cfg Config, claims map[string]any) bool {
	if consumer, ok := cfg.Store.(ConsumingStore); ok {
		consumed, err := consumer.Consume(r.Context(), claims)
		if err != nil {
			if errors.Is(err, ErrTokenNotConsumable) {
				writeJWTError(w, r, &AuthError{
					Title:  "Invalid Refresh Token",
					Status: http.StatusUnprocessableEntity,
					Detail: "refresh token cannot be consumed",
				})
				return false
			}
			if errors.Is(err, ErrConsumeInProgress) {
				writeJWTError(w, r, errConsumeInProgress)
				return false
			}
			log.GetGlobalLogger().Error("JWT token consumption failed", log.E(err))
			writeJWTError(w, r, errConsumptionFailed)
			return false
		}
		if !consumed {
			writeJWTError(w, r, &AuthError{
				Title:  "Token Revoked",
				Status: http.StatusUnauthorized,
				Detail: "token has been revoked",
			})
			return false
		}
		return true
	}

	revoked, err := cfg.Store.IsRevoked(r.Context(), claims)
	if err != nil {
		log.GetGlobalLogger().Error("JWT revocation check failed", log.E(err))
		writeJWTError(w, r, errRevocationCheckFailed)
		return false
	}
	if revoked {
		writeJWTError(w, r, &AuthError{
			Title:  "Token Revoked",
			Status: http.StatusUnauthorized,
			Detail: "token has been revoked",
		})
		return false
	}

	if err := cfg.Store.Revoke(r.Context(), claims); err != nil {
		log.GetGlobalLogger().Error("JWT token revocation failed", log.E(err))
		writeJWTError(w, r, errRevocationFailed)
		return false
	}

	return true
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

		// Advisory check: reject tokens already known to be revoked before
		// spending signing work on them. Consume after minting remains the
		// authoritative single-use check, so a failed read must not block
		// rotation for atomic stores.
		revoked, err := cfg.Store.IsRevoked(r.Context(), claims)
		if err != nil {
			if _, atomic := cfg.Store.(ConsumingStore); !atomic {
				log.GetGlobalLogger().Error("JWT revocation check failed", log.E(err))
				writeJWTError(w, r, errRevocationCheckFailed)
				return
			}
			log.GetGlobalLogger().Warn("JWT revocation pre-check failed", log.E(err))
		} else if revoked {
			writeJWTError(w, r, &AuthError{
				Title:  "Token Revoked",
				Status: http.StatusUnauthorized,
				Detail: "token has been revoked",
			})
			return
		}

		// Extract subject to identify user - in production, fetch fresh claims from database here.
		// The access and refresh tokens share the new jti, so revoking one revokes the pair.
		subject := extractSubject(claims)
		jti, err := generateJTI()
		if err != nil {
			writeJWTError(w, r, errTokenGenerationFailed)
			return
		}
		accessClaims := map[string]any{"sub": subject, JWTClaimJWTID: jti}

		accessToken, err := GenerateAccessToken(r, accessClaims, cfg)
		if err != nil {
			writeJWTError(w, r, errTokenGeneratorNotConfigured)
			return
		}

		// Reuse the pair's claims; GenerateRefreshToken adds exp and type, and
		// preserves the fresh jti set above.
		refreshToken, err := GenerateRefreshToken(r, accessClaims, cfg)
		if err != nil {
			writeJWTError(w, r, errTokenGeneratorNotConfigured)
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
			expiresIn = DefaultConfig.AccessTokenTTL
		}

		// Set both cookies if enabled (access token with Path: /, refresh token with RefreshPath)
		if cfg.Cookie.Enabled {
			cookieCfg := cfg.Cookie
			if cookieCfg.Name == "" {
				cookieCfg.Name = DefaultCookieConfig.Name
			}

			// Access token cookie with Path: /
			accessTTL := cfg.AccessTokenTTL
			if accessTTL == 0 {
				accessTTL = DefaultConfig.AccessTokenTTL
			}
			accessPath := cookieCfg.Path
			if accessPath == "" {
				accessPath = DefaultCookieConfig.Path
			}
			accessCookie := &http.Cookie{
				Name:     cookieCfg.Name,
				Value:    accessToken,
				Path:     accessPath,
				Domain:   cookieCfg.Domain,
				MaxAge:   int(accessTTL.Seconds()),
				Secure:   zconfig.OrDefault(cookieCfg.Secure, true),
				HttpOnly: zconfig.OrDefault(cookieCfg.HttpOnly, true),
				SameSite: cookieCfg.SameSite,
			}
			// Secure defaults to true; it can be disabled explicitly for local
			// HTTP development, so the unconditional check reports a false
			// positive here.
			// codeql[go/cookie-secure-not-set]
			http.SetCookie(w, accessCookie)

			// Refresh token cookie with RefreshPath
			refreshTTL := cfg.RefreshTokenTTL
			if refreshTTL == 0 {
				refreshTTL = DefaultConfig.RefreshTokenTTL
			}
			refreshPath := cookieCfg.RefreshPath
			if refreshPath == "" {
				refreshPath = DefaultCookieConfig.RefreshPath
			}
			refreshName := cookieCfg.RefreshName
			if refreshName == "" {
				refreshName = DefaultCookieConfig.RefreshName
			}
			refreshCookie := &http.Cookie{
				Name:     refreshName,
				Value:    refreshToken,
				Path:     refreshPath,
				Domain:   cookieCfg.Domain,
				MaxAge:   int(refreshTTL.Seconds()),
				Secure:   zconfig.OrDefault(cookieCfg.Secure, true),
				HttpOnly: zconfig.OrDefault(cookieCfg.HttpOnly, true),
				SameSite: cookieCfg.SameSite,
			}
			// codeql[go/cookie-secure-not-set]
			http.SetCookie(w, refreshCookie)
		}

		// Cookie-only mode keeps the tokens out of the response body, where
		// JavaScript could read them. It is only meaningful with cookies on.
		if cfg.Cookie.Enabled && cfg.CookieOnly {
			w.WriteHeader(http.StatusNoContent)
			return
		}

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
			detail := problem.NewDetail(http.StatusMethodNotAllowed, "Method not allowed")
			_ = detail.RenderAuto(w, r)
			return
		}

		if cfg.Store == nil {
			writeJWTError(w, r, errTokenStoreNotConfigured)
			return
		}

		token := refreshTokenFromRequest(r, cfg)
		if token == "" {
			// Do not clear cookies here: without a token this may be a
			// cross-site request. A real client with stale cookies presents
			// the refresh token below.
			w.WriteHeader(http.StatusNoContent)
			return
		}

		claims, err := cfg.Store.Validate(r.Context(), token)
		if err != nil {
			clearAuthCookies(w, cfg)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		normalizedClaims := normalizeClaims(claims)
		if getStringClaim(normalizedClaims, JWTClaimType) != TokenTypeRefresh {
			clearAuthCookies(w, cfg)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		// Atomic stores consume the token, which also covers the
		// already-revoked case. Either result clears the cookies.
		if consumer, ok := cfg.Store.(ConsumingStore); ok {
			if _, err := consumer.Consume(r.Context(), normalizedClaims); err != nil {
				if errors.Is(err, ErrTokenNotConsumable) {
					// The token cannot be consumed, but Revoke may still be
					// able to record it. Do not report success on failure.
					if revErr := cfg.Store.Revoke(r.Context(), normalizedClaims); revErr != nil {
						log.GetGlobalLogger().Error("JWT token revocation failed", log.E(revErr))
						writeJWTError(w, r, errRevocationFailed)
						return
					}
					clearAuthCookies(w, cfg)
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if errors.Is(err, ErrConsumeInProgress) {
					writeJWTError(w, r, errConsumeInProgress)
					return
				}
				log.GetGlobalLogger().Error("JWT token consumption failed", log.E(err))
				writeJWTError(w, r, errConsumptionFailed)
				return
			}
			clearAuthCookies(w, cfg)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		revoked, err := cfg.Store.IsRevoked(r.Context(), normalizedClaims)
		if err != nil {
			log.GetGlobalLogger().Error("JWT revocation check failed", log.E(err))
			writeJWTError(w, r, errRevocationCheckFailed)
			return
		}
		if revoked {
			clearAuthCookies(w, cfg)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if err := cfg.Store.Revoke(r.Context(), normalizedClaims); err != nil {
			// Leave cookies in place so the client can retry logout.
			log.GetGlobalLogger().Error("JWT token revocation failed", log.E(err))
			writeJWTError(w, r, errRevocationFailed)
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
