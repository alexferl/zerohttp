package jwtauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestGenerateAccessToken_NoStore(t *testing.T) {
	cfg := Config{}
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	_, err := GenerateAccessToken(req, map[string]any{"sub": "user"}, cfg)
	zhtest.AssertError(t, err)
}

func TestGenerateRefreshToken_NoStore(t *testing.T) {
	cfg := Config{}
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	_, err := GenerateRefreshToken(req, map[string]any{"sub": "user"}, cfg)
	zhtest.AssertError(t, err)
}

func TestGenerateAccessToken_Success(t *testing.T) {
	store := &mockTokenStore{
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			return "generated-access-token", nil
		},
	}

	cfg := Config{
		Store:          store,
		AccessTokenTTL: 15 * time.Minute,
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	token, err := GenerateAccessToken(req, map[string]any{"sub": "user"}, cfg)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "generated-access-token", token)
}

func TestGenerateRefreshToken_Success(t *testing.T) {
	store := &mockTokenStore{
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			return "generated-refresh-token", nil
		},
	}

	cfg := Config{
		Store:           store,
		RefreshTokenTTL: 7 * 24 * time.Hour,
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	token, err := GenerateRefreshToken(req, map[string]any{"sub": "user"}, cfg)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "generated-refresh-token", token)
}

func TestGenerateAccessToken_StoreError(t *testing.T) {
	store := &mockTokenStore{
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			return "", errors.New("token generation failed")
		},
	}

	cfg := Config{
		Store:          store,
		AccessTokenTTL: 15 * time.Minute,
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	_, err := GenerateAccessToken(req, map[string]any{"sub": "user"}, cfg)
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "token generation failed")
}

func TestGenerateRefreshToken_StoreError(t *testing.T) {
	store := &mockTokenStore{
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			return "", errors.New("token generation failed")
		},
	}

	cfg := Config{
		Store:           store,
		RefreshTokenTTL: 7 * 24 * time.Hour,
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	_, err := GenerateRefreshToken(req, map[string]any{"sub": "user"}, cfg)
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "token generation failed")
}

func TestRefreshTokenHandler(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			if token == "valid-refresh-token" {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
				}, nil
			}
			return nil, errors.New("invalid token")
		},
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			if tokenType == AccessToken {
				return "new-access-token", nil
			}
			return "new-refresh-token", nil
		},
	}

	cfg := Config{
		Store:           store,
		AccessTokenTTL:  15 * time.Minute,
		RefreshTokenTTL: 7 * 24 * time.Hour,
	}

	handler := RefreshTokenHandler(cfg)

	body := `{"refresh_token":"valid-refresh-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)

	var resp map[string]any
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))

	zhtest.AssertEqual(t, "new-access-token", resp["access_token"])
	zhtest.AssertEqual(t, "new-refresh-token", resp["refresh_token"])
	zhtest.AssertEqual(t, "Bearer", resp["token_type"])
}

func TestRefreshTokenHandler_InvalidMethod(t *testing.T) {
	cfg := Config{}
	handler := RefreshTokenHandler(cfg)

	req := httptest.NewRequest(http.MethodGet, "/auth/refresh", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusMethodNotAllowed, rr.Code)

	// Test JSON response
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertWith(t, rr).IsProblemDetail().ProblemDetailDetail("Method not allowed")

	// Test plain text response
	req = httptest.NewRequest(http.MethodGet, "/auth/refresh", nil)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertWith(t, rr).Header(httpx.HeaderContentType, "application/problem+json")
}

func TestRefreshTokenHandler_MissingToken(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return nil, errors.New("invalid token")
		},
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			return "token", nil
		},
	}
	cfg := Config{
		Store: store,
	}
	handler := RefreshTokenHandler(cfg)

	body := `{}`
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnprocessableEntity, rr.Code)
}

func TestRefreshTokenHandler_InvalidToken(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return nil, errors.New("invalid token")
		},
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			return "token", nil
		},
	}

	cfg := Config{
		Store: store,
	}

	handler := RefreshTokenHandler(cfg)

	body := `{"refresh_token":"invalid-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
}

func TestRefreshTokenHandler_NotRefreshToken(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": "access",
			}, nil
		},
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			return "token", nil
		},
	}

	cfg := Config{
		Store: store,
	}

	handler := RefreshTokenHandler(cfg)

	body := `{"refresh_token":"access-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnprocessableEntity, rr.Code)
}

func TestRefreshTokenHandler_TokenRevoked(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
				"jti":  "token-id-123",
			}, nil
		},
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			return "token", nil
		},
		isRevoked: true,
	}

	cfg := Config{
		Store: store,
	}

	handler := RefreshTokenHandler(cfg)

	// Test JSON response
	body := `{"refresh_token":"revoked-refresh-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)

	var errResp AuthError
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &errResp))

	// Test plain text response
	req = httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertContains(t, rr.Header().Get(httpx.HeaderContentType), "application/problem+json")
}

func TestRefreshTokenHandler_TokenAllowed(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
				"jti":  "valid-token-id",
			}, nil
		},
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			if tokenType == AccessToken {
				return "new-access-token", nil
			}
			return "new-refresh-token", nil
		},
		isRevoked: false,
	}

	cfg := Config{
		Store:          store,
		AccessTokenTTL: 15 * time.Minute,
	}

	handler := RefreshTokenHandler(cfg)

	body := `{"refresh_token":"valid-refresh-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
}

func TestRefreshTokenHandler_FallbackRevokeError(t *testing.T) {
	generated := false
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
				"jti":  "token-id",
			}, nil
		},
		generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
			generated = true
			return "new-token", nil
		},
		revokeFunc: func(context.Context, map[string]any) error {
			return errors.New("database error")
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)
	zhtest.AssertTrue(t, generated)
	zhtest.AssertFalse(t, strings.Contains(rr.Body.String(), "access_token"))
}

func TestRefreshTokenHandler_FallbackIsRevokedError(t *testing.T) {
	generated := false
	isRevokedCalls := 0
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
				"jti":  "token-id",
			}, nil
		},
		generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
			generated = true
			return "new-token", nil
		},
		isRevokedFunc: func(context.Context, map[string]any) (bool, error) {
			isRevokedCalls++
			if isRevokedCalls > 1 {
				return false, errors.New("database error")
			}
			return false, nil
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)
	zhtest.AssertTrue(t, generated)
	zhtest.AssertFalse(t, strings.Contains(rr.Body.String(), "access_token"))
}

func TestGenerateAccessToken_DefaultTTL(t *testing.T) {
	store := &mockTokenStore{
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			return "token", nil
		},
	}
	cfg := Config{
		Store:          store,
		AccessTokenTTL: 0, // Should use default
	}
	claims := map[string]any{"sub": "user123"}

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	token, err := GenerateAccessToken(req, claims, cfg)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "token", token)
}

func TestRefreshTokenHandler_StoreError(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
			}, nil
		},
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			if tokenType == AccessToken {
				return "", errors.New("generate failed")
			}
			return "refresh", nil
		},
	}
	cfg := Config{
		Store: store,
	}
	handler := RefreshTokenHandler(cfg)

	body := `{"refresh_token":"valid-refresh-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)
}

// Test for RefreshTokenHandler GenerateRefreshToken error
func TestRefreshTokenHandler_GenerateRefreshTokenError(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
			}, nil
		},
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			if tokenType == RefreshToken {
				return "", errors.New("refresh token generation failed")
			}
			return "access-token", nil
		},
		isRevokedFunc: func(ctx context.Context, claims map[string]any) (bool, error) {
			return false, nil
		},
		revokeFunc: func(ctx context.Context, claims map[string]any) error {
			return nil
		},
	}
	cfg := Config{
		Store: store,
	}
	handler := RefreshTokenHandler(cfg)

	body := `{"refresh_token":"valid-refresh-token"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)
}

func TestRefreshTokenHandler_WithCookieEnabled(t *testing.T) {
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
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			if tokenType == AccessToken {
				return "new-access-token", nil
			}
			return "new-refresh-token", nil
		},
	}

	cfg := Config{
		Store:          store,
		AccessTokenTTL: 15 * time.Minute,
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

	handler := RefreshTokenHandler(cfg)

	t.Run("reads refresh token from cookie when body empty", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader("{}"))
		req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		req.AddCookie(&http.Cookie{Name: "refresh_token", Value: "cookie-refresh-token"})
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		zhtest.AssertEqual(t, http.StatusOK, rr.Code)

		var resp map[string]any
		zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
		zhtest.AssertEqual(t, "new-access-token", resp["access_token"])
		zhtest.AssertEqual(t, "new-refresh-token", resp["refresh_token"])

		// Verify both cookies are set
		cookies := rr.Result().Cookies()
		zhtest.AssertEqual(t, 2, len(cookies))

		// Find access_token cookie (Path: /) and refresh_token cookie (Path: /auth)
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
		zhtest.AssertEqual(t, "new-access-token", accessCookie.Value)

		zhtest.AssertTrue(t, refreshCookie != nil)
		zhtest.AssertEqual(t, "new-refresh-token", refreshCookie.Value)
	})

	t.Run("body takes precedence over cookie", func(t *testing.T) {
		store.validateFunc = func(ctx context.Context, token string) (JWTClaims, error) {
			if token == "body-refresh-token" {
				return map[string]any{
					"sub":  "user456",
					"type": TokenTypeRefresh,
				}, nil
			}
			return nil, errors.New("invalid token")
		}

		body := `{"refresh_token":"body-refresh-token"}`
		req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
		req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		req.AddCookie(&http.Cookie{Name: "jwt_token", Value: "cookie-refresh-token"})
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	})
}

func TestRefreshTokenHandler_CookieDisabled(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
			}, nil
		},
		generateFunc: func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
			return "token", nil
		},
	}

	cfg := Config{
		Store:          store,
		AccessTokenTTL: 15 * time.Minute,
		// Cookie.Enabled defaults to false
	}

	handler := RefreshTokenHandler(cfg)

	t.Run("does not read from cookie when disabled", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader("{}"))
		req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		req.AddCookie(&http.Cookie{Name: "jwt_token", Value: "cookie-token"})
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		// Should fail because cookie reading is disabled
		zhtest.AssertEqual(t, http.StatusUnprocessableEntity, rr.Code)
	})

	t.Run("does not set cookie when disabled", func(t *testing.T) {
		body := `{"refresh_token":"valid-refresh-token"}`
		req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
		req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		zhtest.AssertEqual(t, http.StatusOK, rr.Code)

		// Verify no cookie was set
		zhtest.AssertWith(t, rr).CookieNotExists("jwt_token")
	})
}

func TestJTIEntropyFailure(t *testing.T) {
	old := randRead
	randRead = func([]byte) (int, error) { return 0, errors.New("entropy unavailable") }
	t.Cleanup(func() { randRead = old })

	_, err := generateJTI()
	zhtest.AssertError(t, err)

	_, err = addJTI(map[string]any{"sub": "user123"})
	zhtest.AssertError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	cfg := Config{Store: newLifecycleStore()}
	_, err = GenerateAccessToken(req, map[string]any{"sub": "user123"}, cfg)
	zhtest.AssertError(t, err)
	_, err = GenerateRefreshToken(req, map[string]any{"sub": "user123"}, cfg)
	zhtest.AssertError(t, err)
}

func TestRefreshTokenHandler_GenerateJTIError(t *testing.T) {
	consumeCalled := false
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
				}, nil
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			consumeCalled = true
			return true, nil
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	old := randRead
	randRead = func([]byte) (int, error) { return 0, errors.New("entropy unavailable") }
	t.Cleanup(func() { randRead = old })

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)
	zhtest.AssertFalse(t, consumeCalled)
}

func TestRefreshTokenHandler_GenerateErrorDoesNotConsume(t *testing.T) {
	consumeCalled := false
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "old-jti",
				}, nil
			},
			generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
				return "", errors.New("signing key unavailable")
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			consumeCalled = true
			return true, nil
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)
	zhtest.AssertFalse(t, consumeCalled)
}

func TestRefreshTokenFromRequest_DefaultRefreshName(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.AddCookie(&http.Cookie{Name: DefaultCookieConfig().RefreshName, Value: "cookie-token"})

	rr := httptest.NewRecorder()
	got, fromCookie, err := refreshTokenFromRequest(rr, req, Config{Cookie: CookieConfig{Enabled: true}})

	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "cookie-token", got)
	zhtest.AssertTrue(t, fromCookie)
}

func TestRefreshTokenHandler_NoStore(t *testing.T) {
	handler := RefreshTokenHandler(Config{})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
}

func TestRefreshTokenHandler_PreCheckRevoked(t *testing.T) {
	generated := false
	consumeCalled := false
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "old-jti",
				}, nil
			},
			generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
				generated = true
				return "token", nil
			},
			isRevoked: true,
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			consumeCalled = true
			return true, nil
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
	zhtest.AssertFalse(t, generated)
	zhtest.AssertFalse(t, consumeCalled)
}

func TestRefreshTokenHandler_AdvisoryIsRevokedError(t *testing.T) {
	generated := false
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
				"jti":  "old-jti",
			}, nil
		},
		generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
			generated = true
			return "token", nil
		},
		isRevokedFunc: func(context.Context, map[string]any) (bool, error) {
			return false, errors.New("read path unavailable")
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)
	zhtest.AssertFalse(t, generated)
}

func TestRefreshTokenHandler_FallbackRevokedAfterMint(t *testing.T) {
	generated := false
	revoked := false
	calls := 0
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
				"jti":  "old-jti",
			}, nil
		},
		generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
			generated = true
			return "token", nil
		},
		isRevokedFunc: func(context.Context, map[string]any) (bool, error) {
			calls++
			return calls > 1, nil
		},
		revokeFunc: func(context.Context, map[string]any) error {
			revoked = true
			return nil
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
	zhtest.AssertTrue(t, generated)
	zhtest.AssertFalse(t, revoked)
	zhtest.AssertFalse(t, strings.Contains(rr.Body.String(), "access_token"))
}

func TestRefreshTokenHandler_IsRevokedErrorWithAtomicConsume(t *testing.T) {
	generated := false
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "old-jti",
				}, nil
			},
			generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
				generated = true
				return "token", nil
			},
			isRevokedFunc: func(context.Context, map[string]any) (bool, error) {
				return false, errors.New("read path unavailable")
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			return true, nil
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	zhtest.AssertTrue(t, generated)
	zhtest.AssertTrue(t, strings.Contains(rr.Body.String(), "access_token"))
}

func TestRefreshTokenHandler_UsesAtomicConsume(t *testing.T) {
	var consumedJTI string
	generated := false
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "old-jti",
				}, nil
			},
			generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
				generated = true
				return "token", nil
			},
			isRevokedFunc: func(context.Context, map[string]any) (bool, error) {
				return false, nil
			},
			revokeFunc: func(context.Context, map[string]any) error {
				t.Error("Revoke called during refresh")
				return nil
			},
		},
		consumeFunc: func(_ context.Context, claims map[string]any) (bool, error) {
			consumedJTI, _ = claims[JWTClaimJWTID].(string)
			return true, nil
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	zhtest.AssertEqual(t, "old-jti", consumedJTI)
	zhtest.AssertTrue(t, generated)
}

func TestRefreshTokenHandler_ConsumeRejectsReplay(t *testing.T) {
	generated := false
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "old-jti",
				}, nil
			},
			generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
				generated = true
				return "token", nil
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			return false, nil
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
	zhtest.AssertTrue(t, generated)
	zhtest.AssertFalse(t, strings.Contains(rr.Body.String(), "access_token"))
}

func TestRefreshTokenHandler_ConsumeError(t *testing.T) {
	generated := false
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "old-jti",
				}, nil
			},
			generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
				generated = true
				return "token", nil
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			return false, errors.New("database error")
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)
	zhtest.AssertTrue(t, generated)
	zhtest.AssertFalse(t, strings.Contains(rr.Body.String(), "access_token"))
	var errResp AuthError
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &errResp))
	zhtest.AssertEqual(t, "Token Consumption Failed", errResp.Title)
}

func TestRefreshTokenHandler_ConsumeInProgress(t *testing.T) {
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "old-jti",
				}, nil
			},
			generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
				return "new-token", nil
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			return false, ErrConsumeInProgress
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusConflict, rr.Code)
	zhtest.AssertFalse(t, strings.Contains(rr.Body.String(), "access_token"))
	var errResp AuthError
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &errResp))
	zhtest.AssertEqual(t, "Refresh In Progress", errResp.Title)
}

func TestRefreshTokenHandler_ConsumeRejectsUnconsumable(t *testing.T) {
	store := &mockConsumingTokenStore{
		mockTokenStore: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					"sub":  "user123",
					"type": TokenTypeRefresh,
					"jti":  "old-jti",
				}, nil
			},
			generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
				return "new-token", nil
			},
		},
		consumeFunc: func(context.Context, map[string]any) (bool, error) {
			return false, ErrTokenNotConsumable
		},
	}
	handler := RefreshTokenHandler(Config{Store: store})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnprocessableEntity, rr.Code)
	zhtest.AssertFalse(t, strings.Contains(rr.Body.String(), "access_token"))
}

func TestValidateTokenTTLs(t *testing.T) {
	t.Run("defaults are valid", func(t *testing.T) {
		validateTokenTTLs(Config{})
	})

	t.Run("equal TTLs are valid", func(t *testing.T) {
		validateTokenTTLs(Config{
			AccessTokenTTL:  time.Hour,
			RefreshTokenTTL: time.Hour,
		})
	})

	t.Run("shorter refresh TTL panics", func(t *testing.T) {
		zhtest.AssertPanicContains(t, func() {
			validateTokenTTLs(Config{
				AccessTokenTTL:  2 * time.Hour,
				RefreshTokenTTL: time.Hour,
			})
		}, "RefreshTokenTTL")
	})

	t.Run("New accepts validation-only config", func(t *testing.T) {
		_ = New(Config{
			Store:          &mockTokenStore{},
			AccessTokenTTL: 30 * 24 * time.Hour,
			// RefreshTokenTTL stays at the shorter default; New never mints.
		})
	})
}
