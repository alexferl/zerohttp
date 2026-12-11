package jwtauth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func newLifecycleStore() *HS256Store {
	return NewHS256Store([]byte("this-is-a-32-byte-secret-key-for-tests!!"), HS256Config{Issuer: "test"})
}

func claimsMap(t *testing.T, claims JWTClaims) map[string]any {
	t.Helper()
	switch c := claims.(type) {
	case map[string]any:
		return c
	case HS256Claims:
		return c
	default:
		t.Fatalf("unexpected claims type %T", claims)
		return nil
	}
}

func TestGenerateTokensAddJTI(t *testing.T) {
	store := newLifecycleStore()
	cfg := Config{Store: store, AccessTokenTTL: time.Minute, RefreshTokenTTL: time.Hour}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	ctx := context.Background()

	access, err := GenerateAccessToken(req, HS256Claims{"sub": "user-1"}, cfg)
	zhtest.AssertNoError(t, err)
	accessClaims, err := store.Validate(ctx, access)
	zhtest.AssertNoError(t, err)
	if jti, _ := claimsMap(t, accessClaims)[JWTClaimJWTID].(string); jti == "" {
		t.Fatal("access token was issued without a jti")
	}

	refresh, err := GenerateRefreshToken(req, HS256Claims{"sub": "user-1"}, cfg)
	zhtest.AssertNoError(t, err)
	refreshClaims, err := store.Validate(ctx, refresh)
	zhtest.AssertNoError(t, err)
	if jti, _ := claimsMap(t, refreshClaims)[JWTClaimJWTID].(string); jti == "" {
		t.Fatal("refresh token was issued without a jti")
	}
}

func TestGenerateTokensPreserveProvidedJTI(t *testing.T) {
	store := newLifecycleStore()
	cfg := Config{Store: store, AccessTokenTTL: time.Minute, RefreshTokenTTL: time.Hour}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	ctx := context.Background()
	claims := HS256Claims{"sub": "user-1", JWTClaimJWTID: "pair-jti"}

	access, err := GenerateAccessToken(req, claims, cfg)
	zhtest.AssertNoError(t, err)
	accessClaims, err := store.Validate(ctx, access)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "pair-jti", claimsMap(t, accessClaims)[JWTClaimJWTID])

	refresh, err := GenerateRefreshToken(req, claims, cfg)
	zhtest.AssertNoError(t, err)
	refreshClaims, err := store.Validate(ctx, refresh)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "pair-jti", claimsMap(t, refreshClaims)[JWTClaimJWTID])
}

func TestGenerateTokensNamedMapClaims(t *testing.T) {
	var access, refresh customMapClaims
	store := &mockTokenStore{
		generateFunc: func(_ context.Context, claims JWTClaims, tokenType TokenType, _ time.Duration) (string, error) {
			m, ok := claims.(customMapClaims)
			if !ok {
				return "", fmt.Errorf("claims type = %T, want customMapClaims", claims)
			}
			if tokenType == AccessToken {
				access = m
			} else {
				refresh = m
			}
			return "token", nil
		},
	}
	cfg := Config{Store: store, AccessTokenTTL: time.Minute, RefreshTokenTTL: time.Hour}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	original := customMapClaims{"sub": "user-1"}

	_, err := GenerateAccessToken(req, original, cfg)
	zhtest.AssertNoError(t, err)
	zhtest.AssertNotEmpty(t, access[JWTClaimJWTID])
	_, hasExp := access[JWTClaimExpiration]
	zhtest.AssertTrue(t, hasExp)
	_, hasType := access[JWTClaimType]
	zhtest.AssertFalse(t, hasType)

	_, err = GenerateRefreshToken(req, original, cfg)
	zhtest.AssertNoError(t, err)
	zhtest.AssertNotEmpty(t, refresh[JWTClaimJWTID])
	_, hasExp = refresh[JWTClaimExpiration]
	zhtest.AssertTrue(t, hasExp)
	zhtest.AssertEqual(t, TokenTypeRefresh, refresh[JWTClaimType])

	// The caller's map is copied, not modified.
	_, mutated := original[JWTClaimJWTID]
	zhtest.AssertFalse(t, mutated)
	_, mutated = original[JWTClaimExpiration]
	zhtest.AssertFalse(t, mutated)
}

func TestRefreshTokenHandlerMintsNewJTI(t *testing.T) {
	var accessJTI, refreshJTI string
	store := &mockTokenStore{
		validateFunc: func(_ context.Context, _ string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user-1",
				"type": TokenTypeRefresh,
				"jti":  "old-jti",
			}, nil
		},
		generateFunc: func(_ context.Context, claims JWTClaims, tokenType TokenType, _ time.Duration) (string, error) {
			jti, _ := claims.(map[string]any)[JWTClaimJWTID].(string)
			if tokenType == AccessToken {
				accessJTI = jti
				return "new-access-token", nil
			}
			refreshJTI = jti
			return "new-refresh-token", nil
		},
	}

	cfg := Config{
		Store: store,
		Cookie: CookieConfig{
			Enabled: true,
			Secure:  new(false),
		},
	}
	handler := RefreshTokenHandler(cfg)

	body := `{"refresh_token":"valid-refresh-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	zhtest.AssertTrue(t, accessJTI != "")
	zhtest.AssertTrue(t, refreshJTI != "")
	zhtest.AssertNotEqual(t, "old-jti", accessJTI)
	zhtest.AssertNotEqual(t, "old-jti", refreshJTI)
	// The pair shares one jti so revoking the refresh token revokes both.
	zhtest.AssertEqual(t, accessJTI, refreshJTI)
}

func TestRefreshTokenHandlerCookieOnly(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(_ context.Context, _ string) (JWTClaims, error) {
			return map[string]any{"sub": "user-1", "type": TokenTypeRefresh}, nil
		},
		generateFunc: func(_ context.Context, _ JWTClaims, tokenType TokenType, _ time.Duration) (string, error) {
			if tokenType == AccessToken {
				return "new-access-token", nil
			}
			return "new-refresh-token", nil
		},
	}

	cfg := Config{
		Store: store,
		Cookie: CookieConfig{
			Enabled: true,
			Secure:  new(false),
		},
		CookieOnly: true,
	}
	handler := RefreshTokenHandler(cfg)

	body := `{"refresh_token":"valid-refresh-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
	zhtest.AssertEqual(t, 0, rr.Body.Len())
	zhtest.AssertWith(t, rr).CookieExists("access_token").CookieExists("refresh_token")
}

func TestDeleteRefreshCookie(t *testing.T) {
	cfg := Config{
		Cookie: CookieConfig{
			RefreshName: "custom-refresh",
			RefreshPath: "/api/auth",
			Domain:      "example.com",
			Secure:      new(true),
			HttpOnly:    new(true),
			SameSite:    http.SameSiteLaxMode,
		},
	}

	rr := httptest.NewRecorder()
	DeleteRefreshCookie(rr, cfg)

	cookie := rr.Result().Cookies()[0]
	zhtest.AssertEqual(t, "custom-refresh", cookie.Name)
	zhtest.AssertEqual(t, "", cookie.Value)
	zhtest.AssertEqual(t, "/api/auth", cookie.Path)
	zhtest.AssertEqual(t, "example.com", cookie.Domain)
	zhtest.AssertEqual(t, -1, cookie.MaxAge)
	zhtest.AssertEqual(t, true, cookie.Secure)
	zhtest.AssertEqual(t, true, cookie.HttpOnly)
	zhtest.AssertEqual(t, http.SameSiteLaxMode, cookie.SameSite)
}

func TestDeleteRefreshCookieDefaults(t *testing.T) {
	rr := httptest.NewRecorder()
	DeleteRefreshCookie(rr, Config{})

	cookie := rr.Result().Cookies()[0]
	zhtest.AssertEqual(t, DefaultCookieConfig().RefreshName, cookie.Name)
	zhtest.AssertEqual(t, DefaultCookieConfig().RefreshPath, cookie.Path)
	zhtest.AssertEqual(t, -1, cookie.MaxAge)
}

func TestConfigAppliesTo(t *testing.T) {
	excluded := Config{ExcludedPaths: []string{"/api/public/"}}
	zhtest.AssertFalse(t, excluded.AppliesTo("/api/public/login"))
	zhtest.AssertTrue(t, excluded.AppliesTo("/api/private"))

	included := Config{IncludedPaths: []string{"/api/"}}
	zhtest.AssertTrue(t, included.AppliesTo("/api/notes"))
	zhtest.AssertFalse(t, included.AppliesTo("/assets/app.js"))
}

func TestRefreshTokenHandlerJSONBodyUnchanged(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(_ context.Context, _ string) (JWTClaims, error) {
			return map[string]any{"sub": "user-1", "type": TokenTypeRefresh}, nil
		},
		generateFunc: func(_ context.Context, _ JWTClaims, tokenType TokenType, _ time.Duration) (string, error) {
			if tokenType == AccessToken {
				return "new-access-token", nil
			}
			return "new-refresh-token", nil
		},
	}

	handler := RefreshTokenHandler(Config{Store: store})
	body := `{"refresh_token":"valid-refresh-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	var resp map[string]any
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	zhtest.AssertEqual(t, "new-access-token", resp["access_token"])
}

func TestRefreshTokenHandlerConsumesOldPair(t *testing.T) {
	store := newLifecycleStore()
	cfg := Config{Store: store, AccessTokenTTL: time.Minute, RefreshTokenTTL: time.Hour}
	ctx := context.Background()
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	claims := map[string]any{"sub": "user-1", JWTClaimJWTID: "pair-jti"}

	accessToken, err := GenerateAccessToken(req, claims, cfg)
	zhtest.AssertNoError(t, err)
	refreshToken, err := GenerateRefreshToken(req, claims, cfg)
	zhtest.AssertNoError(t, err)

	accessClaims, err := store.Validate(ctx, accessToken)
	zhtest.AssertNoError(t, err)

	handler := RefreshTokenHandler(cfg)
	body := fmt.Sprintf(`{"refresh_token":%q}`, refreshToken)
	r := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	r.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, r)

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	revoked, err := store.IsRevoked(ctx, normalizeClaims(accessClaims))
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, revoked)

	// Replaying the retired refresh token must fail.
	replay := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	replay.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	replayRR := httptest.NewRecorder()
	handler.ServeHTTP(replayRR, replay)
	zhtest.AssertEqual(t, http.StatusUnauthorized, replayRR.Code)
}

func TestLogoutTokenHandlerRevokesAccessToken(t *testing.T) {
	store := newLifecycleStore()
	cfg := Config{Store: store, AccessTokenTTL: time.Minute, RefreshTokenTTL: time.Hour}
	ctx := context.Background()
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	claims := map[string]any{"sub": "user-1", JWTClaimJWTID: "pair-jti"}

	accessToken, err := GenerateAccessToken(req, claims, cfg)
	zhtest.AssertNoError(t, err)
	refreshToken, err := GenerateRefreshToken(req, claims, cfg)
	zhtest.AssertNoError(t, err)

	accessClaims, err := store.Validate(ctx, accessToken)
	zhtest.AssertNoError(t, err)

	handler := LogoutTokenHandler(cfg)
	body := fmt.Sprintf(`{"refresh_token":%q}`, refreshToken)
	r := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(body))
	r.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, r)

	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
	revoked, err := store.IsRevoked(ctx, normalizeClaims(accessClaims))
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, revoked)
}

func TestRefreshTokenHandlerConsumeFailureSetsNoCookies(t *testing.T) {
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user-1",
					"type": TokenTypeRefresh,
					"jti":  "old-jti",
				}, nil
			},
			generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
				return "new-token", nil
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			return false, nil
		},
	}

	handler := RefreshTokenHandler(Config{
		Store: store,
		Cookie: CookieConfig{
			Enabled: true,
			Secure:  new(false),
		},
		CookieOnly: true,
	})
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
	zhtest.AssertEqual(t, 0, len(rr.Result().Cookies()))
}

func TestRefreshTokenHandler_ConsumeIsAtomic(t *testing.T) {
	var mu sync.Mutex
	consumed := false
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(_ context.Context, _ string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user-1",
					"type": TokenTypeRefresh,
					"jti":  "shared-jti",
				}, nil
			},
			generateFunc: func(_ context.Context, _ JWTClaims, tokenType TokenType, _ time.Duration) (string, error) {
				if tokenType == AccessToken {
					return "new-access-token", nil
				}
				return "new-refresh-token", nil
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			mu.Lock()
			defer mu.Unlock()
			if consumed {
				return false, nil
			}
			consumed = true
			return true, nil
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	const callers = 20
	var wg sync.WaitGroup
	statuses := make(chan int, callers)
	for range callers {
		wg.Go(func() {
			req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
			req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)
			statuses <- rr.Code
		})
	}
	wg.Wait()
	close(statuses)

	successes := 0
	rejected := 0
	for code := range statuses {
		switch code {
		case http.StatusOK:
			successes++
		case http.StatusUnauthorized:
			rejected++
		}
	}
	zhtest.AssertEqual(t, 1, successes)
	zhtest.AssertEqual(t, callers-1, rejected)
}
