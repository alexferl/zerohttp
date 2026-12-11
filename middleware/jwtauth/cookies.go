package jwtauth

import (
	"net/http"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// SetCookie sets the JWT token as a cookie with the configured cookie settings.
// Uses Config.Cookie for cookie attributes. MaxAge defaults to AccessTokenTTL if not set.
func SetCookie(w http.ResponseWriter, token string, cfg Config) {
	cookieCfg := cfg.Cookie
	if cookieCfg.Name == "" {
		cookieCfg.Name = DefaultCookieConfig().Name
	}
	if cookieCfg.Path == "" {
		cookieCfg.Path = DefaultCookieConfig().Path
	}

	maxAge := cookieCfg.MaxAge
	if maxAge == 0 {
		ttl := cfg.AccessTokenTTL
		if ttl == 0 {
			ttl = DefaultConfig().AccessTokenTTL
		}
		maxAge = int(ttl.Seconds())
	}

	cookie := &http.Cookie{
		Name:     cookieCfg.Name,
		Value:    token,
		Path:     cookieCfg.Path,
		Domain:   cookieCfg.Domain,
		MaxAge:   maxAge,
		Secure:   zconfig.OrDefault(cookieCfg.Secure, true),
		HttpOnly: zconfig.OrDefault(cookieCfg.HttpOnly, true),
		SameSite: cookieCfg.SameSite,
	}
	// Secure defaults to true; it can be disabled explicitly for local HTTP
	// development, so the unconditional check reports a false positive here.
	// codeql[go/cookie-secure-not-set]
	http.SetCookie(w, cookie)
}

// DeleteCookie deletes the JWT cookie by setting MaxAge to -1.
func DeleteCookie(w http.ResponseWriter, cfg Config) {
	cookieCfg := cfg.Cookie
	if cookieCfg.Name == "" {
		cookieCfg.Name = DefaultCookieConfig().Name
	}
	if cookieCfg.Path == "" {
		cookieCfg.Path = DefaultCookieConfig().Path
	}

	cookie := &http.Cookie{
		Name:     cookieCfg.Name,
		Value:    "",
		Path:     cookieCfg.Path,
		Domain:   cookieCfg.Domain,
		MaxAge:   -1,
		Secure:   zconfig.OrDefault(cookieCfg.Secure, true),
		HttpOnly: zconfig.OrDefault(cookieCfg.HttpOnly, true),
		SameSite: cookieCfg.SameSite,
	}
	// Secure defaults to true; it can be disabled explicitly for local HTTP
	// development, so the unconditional check reports a false positive here.
	// codeql[go/cookie-secure-not-set]
	http.SetCookie(w, cookie)
}

// DeleteRefreshCookie deletes the refresh token cookie by setting MaxAge to -1.
// Uses Config.Cookie.RefreshName and Config.Cookie.RefreshPath.
func DeleteRefreshCookie(w http.ResponseWriter, cfg Config) {
	cookieCfg := cfg.Cookie
	name := cookieCfg.RefreshName
	if name == "" {
		name = DefaultCookieConfig().RefreshName
	}
	path := cookieCfg.RefreshPath
	if path == "" {
		path = DefaultCookieConfig().RefreshPath
	}

	cookie := &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		Domain:   cookieCfg.Domain,
		MaxAge:   -1,
		Secure:   zconfig.OrDefault(cookieCfg.Secure, true),
		HttpOnly: zconfig.OrDefault(cookieCfg.HttpOnly, true),
		SameSite: cookieCfg.SameSite,
	}
	// Secure defaults to true; it can be disabled explicitly for local HTTP
	// development, so the unconditional check reports a false positive here.
	// codeql[go/cookie-secure-not-set]
	http.SetCookie(w, cookie)
}

// SetRefreshCookie sets the refresh token as a cookie with RefreshPath and RefreshName.
// Uses Config.Cookie.RefreshPath for the cookie path. MaxAge defaults to RefreshTokenTTL.
func SetRefreshCookie(w http.ResponseWriter, token string, cfg Config) {
	cookieCfg := cfg.Cookie
	name := cookieCfg.RefreshName
	if name == "" {
		name = DefaultCookieConfig().RefreshName
	}
	path := cookieCfg.RefreshPath
	if path == "" {
		path = DefaultCookieConfig().RefreshPath
	}

	maxAge := cookieCfg.MaxAge
	if maxAge == 0 {
		ttl := cfg.RefreshTokenTTL
		if ttl == 0 {
			ttl = DefaultConfig().RefreshTokenTTL
		}
		maxAge = int(ttl.Seconds())
	}

	cookie := &http.Cookie{
		Name:     name,
		Value:    token,
		Path:     path,
		Domain:   cookieCfg.Domain,
		MaxAge:   maxAge,
		Secure:   zconfig.OrDefault(cookieCfg.Secure, true),
		HttpOnly: zconfig.OrDefault(cookieCfg.HttpOnly, true),
		SameSite: cookieCfg.SameSite,
	}
	// Secure defaults to true; it can be disabled explicitly for local HTTP
	// development, so the unconditional check reports a false positive here.
	// codeql[go/cookie-secure-not-set]
	http.SetCookie(w, cookie)
}

// CookieExtractor returns an extractor that extracts the JWT token from a cookie.
// Use this as the Extractor in Config to enable cookie-only authentication.
func CookieExtractor(cookieName string) func(r *http.Request) string {
	return func(r *http.Request) string {
		cookie, err := r.Cookie(cookieName)
		if err == nil && cookie.Value != "" {
			return cookie.Value
		}
		return ""
	}
}

// HeaderOrCookieExtractor returns an extractor that first checks the Authorization header,
// then falls back to the specified cookie name.
func HeaderOrCookieExtractor(cookieName string) func(r *http.Request) string {
	return func(r *http.Request) string {
		// First try Authorization header
		token := extractBearerToken(r)
		if token != "" {
			return token
		}

		// Fall back to cookie
		cookie, err := r.Cookie(cookieName)
		if err == nil && cookie.Value != "" {
			return cookie.Value
		}

		return ""
	}
}
