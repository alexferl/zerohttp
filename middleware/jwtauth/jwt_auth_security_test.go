package jwtauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestCookieHelpersApplyDefaults(t *testing.T) {
	cfg := Config{Cookie: CookieConfig{Enabled: true}}

	rr := httptest.NewRecorder()
	SetCookie(rr, "access-token", cfg)
	SetRefreshCookie(rr, "refresh-token", cfg)
	DeleteCookie(rr, cfg)
	DeleteRefreshCookie(rr, cfg)

	cookies := rr.Result().Cookies()
	byName := make(map[string]*http.Cookie, len(cookies))
	for _, cookie := range cookies {
		if cookie.MaxAge >= 0 {
			byName[cookie.Name] = cookie
		}
	}

	access := byName[DefaultCookieConfig().Name]
	zhtest.AssertNotNil(t, access)
	zhtest.AssertEqual(t, "/", access.Path)
	zhtest.AssertEqual(t, http.SameSiteStrictMode, access.SameSite)
	zhtest.AssertTrue(t, access.Secure)
	zhtest.AssertTrue(t, access.HttpOnly)
	zhtest.AssertEqual(t, int(DefaultConfig().AccessTokenTTL.Seconds()), access.MaxAge)

	refresh := byName[DefaultCookieConfig().RefreshName]
	zhtest.AssertNotNil(t, refresh)
	zhtest.AssertEqual(t, DefaultCookieConfig().RefreshPath, refresh.Path)
	zhtest.AssertEqual(t, http.SameSiteStrictMode, refresh.SameSite)
	zhtest.AssertTrue(t, refresh.Secure)
	zhtest.AssertTrue(t, refresh.HttpOnly)
	zhtest.AssertEqual(t, int(DefaultConfig().RefreshTokenTTL.Seconds()), refresh.MaxAge)

	// DeleteCookie and DeleteRefreshCookie emit the same names a second time
	// with an expiry. Result().Cookies keeps both, so check every deletion.
	deletions := 0
	for _, cookie := range cookies {
		if cookie.MaxAge < 0 {
			deletions++
			zhtest.AssertEqual(t, http.SameSiteStrictMode, cookie.SameSite)
			zhtest.AssertTrue(t, cookie.Secure)
			zhtest.AssertTrue(t, cookie.HttpOnly)
		}
	}
	zhtest.AssertEqual(t, 2, deletions)
}

func TestTokenHandlersRespectCookieMaxAgeAndNoStore(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject: "user",
				JWTClaimType:    TokenTypeRefresh,
			}, nil
		},
		generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
			return "generated-token", nil
		},
	}

	cfg := Config{
		Store:           store,
		AccessTokenTTL:  time.Minute,
		RefreshTokenTTL: time.Hour,
		Cookie: CookieConfig{
			Enabled: true,
			MaxAge:  120,
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	RefreshTokenHandler(cfg).ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	zhtest.AssertEqual(t, "no-store", rr.Header().Get(httpx.HeaderCacheControl))
	zhtest.AssertEqual(t, "no-cache", rr.Header().Get(httpx.HeaderPragma))

	for _, cookie := range rr.Result().Cookies() {
		zhtest.AssertEqual(t, 120, cookie.MaxAge)
		zhtest.AssertEqual(t, http.SameSiteStrictMode, cookie.SameSite)
	}
}

func TestRefreshTokenHandlerCookieOnlySetsNoStore(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject: "user",
				JWTClaimType:    TokenTypeRefresh,
			}, nil
		},
		generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
			return "generated-token", nil
		},
	}

	cfg := Config{
		Store:      store,
		CookieOnly: true,
		Cookie:     CookieConfig{Enabled: true},
	}

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	RefreshTokenHandler(cfg).ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
	zhtest.AssertEqual(t, "no-store", rr.Header().Get(httpx.HeaderCacheControl))
	zhtest.AssertEqual(t, "no-cache", rr.Header().Get(httpx.HeaderPragma))
}

func TestJWTAuthSetsChallengeForMissingToken(t *testing.T) {
	middleware := New(Config{
		Store: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{"sub": "user"}, nil
			},
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	rr := httptest.NewRecorder()
	middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
	zhtest.AssertEqual(t, "Bearer", rr.Header().Get(httpx.HeaderWWWAuthenticate))
}

func TestTokenHandlerMethodNotAllowedUsesErrorHandler(t *testing.T) {
	called := false
	cfg := Config{
		Store: &mockTokenStore{},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request) {
			called = true
			zhtest.AssertNotNil(t, GetError(r))
			w.WriteHeader(http.StatusTeapot)
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/auth/refresh", nil)
	rr := httptest.NewRecorder()
	RefreshTokenHandler(cfg).ServeHTTP(rr, req)

	zhtest.AssertTrue(t, called)
	zhtest.AssertEqual(t, http.StatusTeapot, rr.Code)
	zhtest.AssertEqual(t, http.MethodPost, rr.Header().Get(httpx.HeaderAllow))
}

func TestTokenHandlerRejectsOversizedBody(t *testing.T) {
	cfg := Config{Store: &mockTokenStore{}}
	body := `{"refresh_token":"` + strings.Repeat("a", int(maxTokenRequestBytes)) + `"}`

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	rr := httptest.NewRecorder()
	RefreshTokenHandler(cfg).ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusRequestEntityTooLarge, rr.Code)
}

func TestTokenHandlerUsesErrorHandlerForMissingToken(t *testing.T) {
	called := false
	cfg := Config{
		Store: &mockTokenStore{},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(http.StatusTeapot)
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", nil)
	rr := httptest.NewRecorder()
	RefreshTokenHandler(cfg).ServeHTTP(rr, req)

	zhtest.AssertTrue(t, called)
	zhtest.AssertEqual(t, http.StatusTeapot, rr.Code)
}

func TestLogoutTokenHandlerRejectsCrossSiteCookieRequest(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject: "user",
				JWTClaimType:    TokenTypeRefresh,
			}, nil
		},
	}
	cfg := Config{Store: store, Cookie: CookieConfig{Enabled: true}}

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.Host = "example.com"
	req.AddCookie(&http.Cookie{Name: DefaultCookieConfig().RefreshName, Value: "cookie-token"})
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rr := httptest.NewRecorder()
	LogoutTokenHandler(cfg).ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusForbidden, rr.Code)
	zhtest.AssertEqual(t, `Bearer error="insufficient_scope"`, rr.Header().Get(httpx.HeaderWWWAuthenticate))
	zhtest.AssertEqual(t, 0, len(rr.Result().Cookies()))
}

func TestLogoutTokenHandlerAllowsSameSiteCookieRequest(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject: "user",
				JWTClaimType:    TokenTypeRefresh,
			}, nil
		},
	}
	cfg := Config{Store: store, Cookie: CookieConfig{Enabled: true}}

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.Host = "example.com"
	req.AddCookie(&http.Cookie{Name: DefaultCookieConfig().RefreshName, Value: "cookie-token"})
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rr := httptest.NewRecorder()
	LogoutTokenHandler(cfg).ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
	zhtest.AssertEqual(t, 2, len(rr.Result().Cookies()))
}

func TestLogoutTokenHandlerRejectsCrossSiteOrigin(t *testing.T) {
	cfg := Config{
		Store: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					JWTClaimSubject: "user",
					JWTClaimType:    TokenTypeRefresh,
				}, nil
			},
		},
		Cookie: CookieConfig{Enabled: true},
	}

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.Host = "example.com"
	req.AddCookie(&http.Cookie{Name: DefaultCookieConfig().RefreshName, Value: "cookie-token"})
	req.Header.Set(httpx.HeaderOrigin, "https://evil.example")
	rr := httptest.NewRecorder()
	LogoutTokenHandler(cfg).ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusForbidden, rr.Code)

	req = httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.Host = "example.com"
	req.AddCookie(&http.Cookie{Name: DefaultCookieConfig().RefreshName, Value: "cookie-token"})
	req.Header.Set(httpx.HeaderOrigin, "https://example.com")
	rr = httptest.NewRecorder()
	LogoutTokenHandler(cfg).ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
}

func TestGenerateTokenPairSharesJTI(t *testing.T) {
	var claimsSeen []map[string]any
	store := &mockTokenStore{
		generateFunc: func(_ context.Context, claims JWTClaims, tokenType TokenType, _ time.Duration) (string, error) {
			claimsMap, ok := claimsToMap(claims)
			zhtest.AssertTrue(t, ok)
			claimsSeen = append(claimsSeen, deepCopyMap(claimsMap))
			if tokenType == AccessToken {
				return "access-token", nil
			}
			return "refresh-token", nil
		},
	}

	cfg := Config{
		Store:           store,
		AccessTokenTTL:  time.Minute,
		RefreshTokenTTL: time.Hour,
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	accessToken, refreshToken, err := GenerateTokenPair(req, map[string]any{"sub": "user"}, cfg)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "access-token", accessToken)
	zhtest.AssertEqual(t, "refresh-token", refreshToken)
	zhtest.AssertEqual(t, 2, len(claimsSeen))
	zhtest.AssertEqual(t, claimsSeen[0][JWTClaimJWTID], claimsSeen[1][JWTClaimJWTID])
	zhtest.AssertEqual(t, TokenTypeRefresh, claimsSeen[1][JWTClaimType])
	zhtest.AssertEqual(t, nil, claimsSeen[0][JWTClaimType])
}

func TestRefreshTokenHandlerRejectsCrossSiteCookieRequest(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject: "user",
				JWTClaimType:    TokenTypeRefresh,
			}, nil
		},
		generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
			t.Fatal("token generation must not run for a cross-site request")
			return "", nil
		},
	}
	cfg := Config{Store: store, Cookie: CookieConfig{Enabled: true}}

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", nil)
	req.AddCookie(&http.Cookie{Name: DefaultCookieConfig().RefreshName, Value: "cookie-token"})
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rr := httptest.NewRecorder()
	RefreshTokenHandler(cfg).ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusForbidden, rr.Code)
}
