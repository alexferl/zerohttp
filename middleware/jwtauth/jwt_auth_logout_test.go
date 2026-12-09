package jwtauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/zhtest"
)

func TestLogoutTokenHandler(t *testing.T) {
	revokeCalled := false
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
				"jti":  "token-id-123",
			}, nil
		},
		revokeFunc: func(ctx context.Context, claims map[string]any) error {
			revokeCalled = true
			return nil
		},
	}

	cfg := Config{
		Store: store,
	}

	handler := LogoutTokenHandler(cfg)

	body := `{"refresh_token":"valid-refresh-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertTrue(t, revokeCalled)
	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
}

func TestLogoutTokenHandler_InvalidMethod(t *testing.T) {
	cfg := Config{}
	handler := LogoutTokenHandler(cfg)

	req := httptest.NewRequest(http.MethodGet, "/auth/logout", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusMethodNotAllowed, rr.Code)

	// Test JSON response
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertWith(t, rr).IsProblemDetail().ProblemDetailDetail("Method not allowed")

	// Test plain text response
	req = httptest.NewRequest(http.MethodGet, "/auth/logout", nil)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertWith(t, rr).Header(httpx.HeaderContentType, "application/problem+json")
}

func TestLogoutTokenHandler_NoTokenStore(t *testing.T) {
	cfg := Config{}
	handler := LogoutTokenHandler(cfg)

	body := `{"refresh_token":"some-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
}

func TestLogoutTokenHandler_MissingToken(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return nil, errors.New("invalid token")
		},
	}

	cfg := Config{
		Store: store,
	}
	handler := LogoutTokenHandler(cfg)

	body := `{}`
	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	// Logout is idempotent: a missing refresh token still reports success
	// without modifying cookies.
	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
	zhtest.AssertEqual(t, 0, len(rr.Result().Cookies()))
}

func TestLogoutTokenHandler_InvalidToken(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return nil, errors.New("invalid token")
		},
	}

	cfg := Config{
		Store: store,
	}

	handler := LogoutTokenHandler(cfg)

	body := `{"refresh_token":"invalid-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	// An invalid refresh token is treated as an already-ended session.
	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
}

func TestLogoutTokenHandler_NotRefreshToken(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": "access",
			}, nil
		},
	}

	cfg := Config{
		Store: store,
	}

	handler := LogoutTokenHandler(cfg)

	body := `{"refresh_token":"access-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	// An access token is not a refresh token; logout still ends the client session.
	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
}

func TestLogoutTokenHandler_RevokeError(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
				"jti":  "token-id-123",
			}, nil
		},
		revokeFunc: func(ctx context.Context, claims map[string]any) error {
			return errors.New("database error")
		},
	}

	cfg := Config{
		Store: store,
	}

	handler := LogoutTokenHandler(cfg)

	// Test JSON response
	body := `{"refresh_token":"valid-refresh-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)

	var errResp AuthError
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &errResp))

	// Test JSON response without Accept header (defaults to JSON)
	req = httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertContains(t, rr.Header().Get(httpx.HeaderContentType), httpx.MIMEApplicationProblemJSON)
}

func TestLogoutTokenHandler_AlreadyRevoked(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
			}, nil
		},
		isRevoked: true,
	}
	cfg := Config{
		Store: store,
	}
	handler := LogoutTokenHandler(cfg)

	body := `{"refresh_token":"valid-refresh-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	// Replaying logout with an already-revoked token is a no-op.
	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
}

func TestLogoutTokenHandler_NoTokenDoesNotClearCookies(t *testing.T) {
	cfg := Config{
		Store: &mockTokenStore{},
		Cookie: CookieConfig{
			Enabled:     true,
			Name:        "access_token",
			Path:        "/",
			RefreshPath: "/auth",
			RefreshName: "refresh_token",
			Secure:      new(true),
			HttpOnly:    new(true),
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader("{}"))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	LogoutTokenHandler(cfg).ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
	// Without a presented token, an unauthenticated cross-site request must
	// not be able to clear the browser's cookies.
	zhtest.AssertEqual(t, 0, len(rr.Result().Cookies()))
}

func TestLogoutTokenHandler_InvalidTokenClearsCookies(t *testing.T) {
	cfg := Config{
		Store: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return nil, errors.New("expired")
			},
		},
		Cookie: CookieConfig{
			Enabled:     true,
			Name:        "access_token",
			Path:        "/",
			RefreshPath: "/auth",
			RefreshName: "refresh_token",
			Secure:      new(true),
			HttpOnly:    new(true),
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(`{"refresh_token":"expired"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	LogoutTokenHandler(cfg).ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
	zhtest.AssertEqual(t, 2, len(rr.Result().Cookies()))
}

func TestLogoutTokenHandler_RevokeErrorKeepsCookies(t *testing.T) {
	cfg := Config{
		Store: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "token-id-123",
				}, nil
			},
			revokeFunc: func(context.Context, map[string]any) error {
				return errors.New("database error")
			},
		},
		Cookie: CookieConfig{
			Enabled:     true,
			Name:        "access_token",
			Path:        "/",
			RefreshPath: "/auth",
			RefreshName: "refresh_token",
			Secure:      new(true),
			HttpOnly:    new(true),
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(`{"refresh_token":"valid"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	LogoutTokenHandler(cfg).ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)
	// Cookies stay so the client can retry the failed revocation.
	zhtest.AssertEqual(t, 0, len(rr.Result().Cookies()))
}

func TestLogoutTokenHandler_WithCookieEnabled(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			if token == "cookie-refresh-token" {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
				}, nil
			}
			return nil, errors.New("invalid token")
		},
	}

	cfg := Config{
		Store: store,
		Cookie: CookieConfig{
			Enabled:     true,
			Name:        "access_token",
			Path:        "/",
			RefreshPath: "/auth",
			RefreshName: "refresh_token",
			Secure:      new(true),
			HttpOnly:    new(true),
		},
	}

	handler := LogoutTokenHandler(cfg)

	t.Run("reads refresh token from cookie and deletes cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader("{}"))
		req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		req.AddCookie(&http.Cookie{Name: "refresh_token", Value: "cookie-refresh-token"})
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)

		// Verify both cookies are deleted
		cookies := rr.Result().Cookies()
		zhtest.AssertEqual(t, 2, len(cookies))

		// Find deleted access_token cookie (Path: /) and refresh_token cookie (Path: /auth)
		var accessCookie, refreshCookie *http.Cookie
		for _, c := range cookies {
			if c.Name == "access_token" && c.Path == "/" {
				accessCookie = c
			}
			if c.Name == "refresh_token" && c.Path == "/auth" {
				refreshCookie = c
			}
		}

		zhtest.AssertTrue(t, accessCookie != nil)
		zhtest.AssertEqual(t, "", accessCookie.Value)
		zhtest.AssertEqual(t, -1, accessCookie.MaxAge)

		zhtest.AssertTrue(t, refreshCookie != nil)
		zhtest.AssertEqual(t, "", refreshCookie.Value)
		zhtest.AssertEqual(t, -1, refreshCookie.MaxAge)
	})
}

func TestLogoutTokenHandler_UsesConsume(t *testing.T) {
	consumed := false
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "token-id",
				}, nil
			},
			isRevokedFunc: func(context.Context, map[string]any) (bool, error) {
				t.Error("IsRevoked called on a ConsumingStore")
				return false, nil
			},
			revokeFunc: func(context.Context, map[string]any) error {
				t.Error("Revoke called on a ConsumingStore")
				return nil
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			consumed = true
			return true, nil
		},
	}
	handler := LogoutTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
	zhtest.AssertTrue(t, consumed)
}

func TestLogoutTokenHandler_ConsumeError(t *testing.T) {
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "token-id",
				}, nil
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			return false, errors.New("database error")
		},
	}
	handler := LogoutTokenHandler(Config{Store: store, Cookie: CookieConfig{Enabled: true}})

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)
	zhtest.AssertEqual(t, 0, len(rr.Header().Values("Set-Cookie")))
}

func TestLogoutTokenHandler_ConsumeInProgress(t *testing.T) {
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "token-id",
				}, nil
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			return false, ErrConsumeInProgress
		},
	}
	handler := LogoutTokenHandler(Config{Store: store, Cookie: CookieConfig{Enabled: true}})

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusConflict, rr.Code)
	zhtest.AssertEqual(t, 0, len(rr.Header().Values("Set-Cookie")))
}

func TestLogoutTokenHandler_ConsumeUnconsumable(t *testing.T) {
	revoked := false
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "token-id",
				}, nil
			},
			revokeFunc: func(context.Context, map[string]any) error {
				revoked = true
				return nil
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			return false, ErrTokenNotConsumable
		},
	}
	handler := LogoutTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)
	zhtest.AssertTrue(t, revoked)
}

func TestLogoutTokenHandler_ConsumeUnconsumableRevokeError(t *testing.T) {
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "token-id",
				}, nil
			},
			revokeFunc: func(context.Context, map[string]any) error {
				return errors.New("database error")
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			return false, ErrTokenNotConsumable
		},
	}
	handler := LogoutTokenHandler(Config{Store: store, Cookie: CookieConfig{Enabled: true}})

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)
	zhtest.AssertEqual(t, 0, len(rr.Header().Values("Set-Cookie")))
}

func TestLogoutTokenHandler_IsRevokedError(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
				"jti":  "token-id",
			}, nil
		},
		isRevokedFunc: func(context.Context, map[string]any) (bool, error) {
			return false, errors.New("database error")
		},
	}
	handler := LogoutTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)
}
