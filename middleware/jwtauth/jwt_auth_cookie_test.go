package jwtauth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestSetCookie(t *testing.T) {
	cfg := Config{
		AccessTokenTTL: 15 * time.Minute,
		Cookie: CookieConfig{
			Name:     "auth_token",
			Path:     "/api",
			Secure:   new(true),
			HttpOnly: new(true),
			SameSite: http.SameSiteStrictMode,
		},
	}

	rr := httptest.NewRecorder()
	SetCookie(rr, "my-jwt-token", cfg)

	zhtest.AssertWith(t, rr).CookieExists("auth_token")
	cookie := rr.Result().Cookies()[0]
	zhtest.AssertEqual(t, "my-jwt-token", cookie.Value)
	zhtest.AssertEqual(t, "/api", cookie.Path)
	zhtest.AssertEqual(t, true, cookie.Secure)
	zhtest.AssertEqual(t, true, cookie.HttpOnly)
	zhtest.AssertEqual(t, http.SameSiteStrictMode, cookie.SameSite)
	zhtest.AssertEqual(t, int(15*time.Minute.Seconds()), cookie.MaxAge)
}

func TestSetCookie_Defaults(t *testing.T) {
	cfg := Config{
		AccessTokenTTL: 30 * time.Minute,
	}

	rr := httptest.NewRecorder()
	SetCookie(rr, "my-jwt-token", cfg)

	zhtest.AssertWith(t, rr).CookieExists("access_token")
	cookie := rr.Result().Cookies()[0]
	zhtest.AssertEqual(t, "/", cookie.Path)
	zhtest.AssertEqual(t, int(30*time.Minute.Seconds()), cookie.MaxAge)
	// Secure and HttpOnly must be on unless explicitly disabled.
	zhtest.AssertEqual(t, true, cookie.Secure)
	zhtest.AssertEqual(t, true, cookie.HttpOnly)
}

func TestSetCookie_ExplicitInsecure(t *testing.T) {
	cfg := Config{
		Cookie: CookieConfig{
			Secure:   new(false),
			HttpOnly: new(false),
		},
	}

	rr := httptest.NewRecorder()
	SetCookie(rr, "my-jwt-token", cfg)

	cookie := rr.Result().Cookies()[0]
	zhtest.AssertEqual(t, false, cookie.Secure)
	zhtest.AssertEqual(t, false, cookie.HttpOnly)
}

// A partial CookieConfig must not clear the Secure/HttpOnly defaults. Regression
// test for a merge that copied zero-value bools over DefaultCookieConfig().
func TestCookieConfig_PartialMergeKeepsSecureDefaults(t *testing.T) {
	cfg := Config{
		Cookie: CookieConfig{
			Enabled: true,
			Path:    "/",
		},
	}

	rr := httptest.NewRecorder()
	SetCookie(rr, "my-jwt-token", cfg)

	cookie := rr.Result().Cookies()[0]
	zhtest.AssertEqual(t, true, cookie.Secure)
	zhtest.AssertEqual(t, true, cookie.HttpOnly)
}

func TestSetCookie_DefaultTTL(t *testing.T) {
	cfg := Config{} // AccessTokenTTL defaults to 15 minutes

	rr := httptest.NewRecorder()
	SetCookie(rr, "my-jwt-token", cfg)

	zhtest.AssertWith(t, rr).CookieExists("access_token")
	cookie := rr.Result().Cookies()[0]
	zhtest.AssertEqual(t, int(15*time.Minute.Seconds()), cookie.MaxAge)
}

func TestSetRefreshCookie(t *testing.T) {
	cfg := Config{
		RefreshTokenTTL: 7 * 24 * time.Hour,
		Cookie: CookieConfig{
			RefreshName: "refresh_token",
			RefreshPath: "/auth",
			Secure:      new(true),
			HttpOnly:    new(true),
			SameSite:    http.SameSiteStrictMode,
		},
	}

	rr := httptest.NewRecorder()
	SetRefreshCookie(rr, "my-refresh-token", cfg)

	zhtest.AssertWith(t, rr).CookieExists("refresh_token")
	cookie := rr.Result().Cookies()[0]
	zhtest.AssertEqual(t, "my-refresh-token", cookie.Value)
	zhtest.AssertEqual(t, "/auth", cookie.Path)
	zhtest.AssertEqual(t, true, cookie.Secure)
	zhtest.AssertEqual(t, true, cookie.HttpOnly)
	zhtest.AssertEqual(t, http.SameSiteStrictMode, cookie.SameSite)
	zhtest.AssertEqual(t, int(7*24*time.Hour.Seconds()), cookie.MaxAge)
}

func TestSetRefreshCookie_Defaults(t *testing.T) {
	cfg := Config{
		RefreshTokenTTL: 30 * 24 * time.Hour,
	}

	rr := httptest.NewRecorder()
	SetRefreshCookie(rr, "my-refresh-token", cfg)

	zhtest.AssertWith(t, rr).CookieExists("refresh_token")
	cookie := rr.Result().Cookies()[0]
	zhtest.AssertEqual(t, "/auth", cookie.Path)
	zhtest.AssertEqual(t, int(30*24*time.Hour.Seconds()), cookie.MaxAge)
}

func TestSetRefreshCookie_DefaultTTL(t *testing.T) {
	cfg := Config{} // RefreshTokenTTL defaults to 7 days

	rr := httptest.NewRecorder()
	SetRefreshCookie(rr, "my-refresh-token", cfg)

	zhtest.AssertWith(t, rr).CookieExists("refresh_token")
	cookie := rr.Result().Cookies()[0]
	zhtest.AssertEqual(t, int(7*24*time.Hour.Seconds()), cookie.MaxAge)
}

func TestDeleteCookie(t *testing.T) {
	cfg := Config{
		Cookie: CookieConfig{
			Name:     "auth_token",
			Path:     "/api",
			Secure:   new(true),
			HttpOnly: new(true),
		},
	}

	rr := httptest.NewRecorder()
	DeleteCookie(rr, cfg)

	zhtest.AssertWith(t, rr).CookieExists("auth_token")
	cookie := rr.Result().Cookies()[0]
	zhtest.AssertEqual(t, "", cookie.Value)
	zhtest.AssertEqual(t, "/api", cookie.Path)
	zhtest.AssertEqual(t, -1, cookie.MaxAge)
}

func TestDeleteCookie_Defaults(t *testing.T) {
	cfg := Config{}

	rr := httptest.NewRecorder()
	DeleteCookie(rr, cfg)

	zhtest.AssertWith(t, rr).CookieExists("access_token")
	cookie := rr.Result().Cookies()[0]
	zhtest.AssertEqual(t, "/", cookie.Path)
	zhtest.AssertEqual(t, -1, cookie.MaxAge)
}

func TestCookieExtractor(t *testing.T) {
	extractor := CookieExtractor("jwt_token")

	t.Run("cookie present", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: "jwt_token", Value: "cookie-token"})

		token := extractor(req)
		zhtest.AssertEqual(t, "cookie-token", token)
	})

	t.Run("cookie missing", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)

		token := extractor(req)
		zhtest.AssertEqual(t, "", token)
	})

	t.Run("wrong cookie name", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: "other_cookie", Value: "other-token"})

		token := extractor(req)
		zhtest.AssertEqual(t, "", token)
	})
}

func TestHeaderOrCookieExtractor(t *testing.T) {
	extractor := HeaderOrCookieExtractor("jwt_token")

	t.Run("header takes precedence", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer header-token")
		req.AddCookie(&http.Cookie{Name: "jwt_token", Value: "cookie-token"})

		token := extractor(req)
		zhtest.AssertEqual(t, "header-token", token)
	})

	t.Run("falls back to cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: "jwt_token", Value: "cookie-token"})

		token := extractor(req)
		zhtest.AssertEqual(t, "cookie-token", token)
	})

	t.Run("no header no cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)

		token := extractor(req)
		zhtest.AssertEqual(t, "", token)
	})
}
