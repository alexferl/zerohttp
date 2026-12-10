package jwtauth

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/zhtest"
)

type validatorFunc func(ctx context.Context, token string) (JWTClaims, error)

func (f validatorFunc) Validate(ctx context.Context, token string) (JWTClaims, error) {
	return f(ctx, token)
}

type generatorFunc func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error)

func (f generatorFunc) Generate(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
	return f(ctx, claims, tokenType, ttl)
}

func protectedRequest(token string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAuthorization, httpx.AuthSchemeBearer+" "+token)
	return req
}

func TestJWTAuth_RequiresExpiration(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{"sub": "user123"}, nil
		},
		skipExpirationInjection: true,
	}

	tests := []struct {
		name       string
		cfg        Config
		wantStatus int
	}{
		{
			name:       "missing exp rejected by default",
			cfg:        Config{Store: store},
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "missing exp allowed explicitly",
			cfg:        Config{Store: store, AllowMissingExpiration: true},
			wantStatus: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := New(tt.cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			}))

			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, protectedRequest("valid-token"))
			zhtest.AssertEqual(t, tt.wantStatus, rr.Code)
		})
	}
}

func TestJWTAuth_RejectsUnusableClaims(t *testing.T) {
	tests := []struct {
		name   string
		claims JWTClaims
	}{
		{name: "nil claims", claims: nil},
		{name: "typed nil map", claims: map[string]any(nil)},
		{name: "non-map claims", claims: "not-a-map"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &mockTokenStore{
				validateFunc: func(context.Context, string) (JWTClaims, error) {
					return tt.claims, nil
				},
				skipExpirationInjection: true,
			}
			handler := New(Config{Store: store})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Fatal("handler must not run for unusable claims")
			}))

			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, protectedRequest("valid-token"))
			zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
		})
	}
}

func TestJWTAuth_AllowMissingExpirationDoesNotWeakenHS256(t *testing.T) {
	secret := []byte("this-is-a-32-byte-secret-key-for-tests!!")
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user123"}`))
	signature := signHS256(header+"."+payload, secret)

	handler := New(Config{
		Store:                  NewHS256Store(secret, HS256Config{}),
		AllowMissingExpiration: true,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("handler must not run for a token without exp")
	}))

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, protectedRequest(header+"."+payload+"."+signature))
	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
}

func TestJWTAuth_RejectsInvalidExpirationWhenMissingAllowed(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject:    "user123",
				JWTClaimExpiration: "never",
			}, nil
		},
		skipExpirationInjection: true,
	}
	handler := New(Config{
		Store:                  store,
		AllowMissingExpiration: true,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("handler must not run for an invalid exp claim")
	}))

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, protectedRequest("valid-token"))
	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
}

func TestDeepCopyMap_TypedAndNilValues(t *testing.T) {
	original := map[string]any{
		"nil":     nil,
		"strings": []string{"a", "b"},
		"typed":   map[string]string{"tenant": "a"},
	}

	copied := deepCopyMap(original)
	zhtest.AssertNil(t, copied["nil"])

	stringsCopy := copied["strings"].([]string)
	original["strings"].([]string)[0] = "mutated"
	zhtest.AssertEqual(t, "a", stringsCopy[0])

	typedCopy := copied["typed"].(map[string]string)
	original["typed"].(map[string]string)["tenant"] = "mutated"
	zhtest.AssertEqual(t, "a", typedCopy["tenant"])
}

func TestJWTAuth_IsolatesClaims(t *testing.T) {
	original := map[string]any{
		"sub":              "user123",
		JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
		"roles":            []string{"reader"},
		"profile": map[string]any{
			"tenant": "tenant-a",
		},
	}

	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return original, nil
		},
	}

	onSuccessCalled := false
	handler := New(Config{
		Store: store,
		OnSuccess: func(_ *http.Request, claims JWTClaims) {
			onSuccessCalled = true
			received := claims.(map[string]any)
			received["roles"].([]string)[0] = "admin"
			received["profile"].(map[string]any)["tenant"] = "callback-mutation"
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims := GetClaims(r).Raw().(map[string]any)
		zhtest.AssertEqual(t, "reader", claims["roles"].([]string)[0])
		zhtest.AssertEqual(t, "tenant-a", claims["profile"].(map[string]any)["tenant"])

		claims["roles"].([]string)[0] = "writer"
		claims["profile"].(map[string]any)["tenant"] = "handler-mutation"
		w.WriteHeader(http.StatusOK)
	}))

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, protectedRequest("valid-token"))

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	zhtest.AssertTrue(t, onSuccessCalled)
	zhtest.AssertEqual(t, "reader", original["roles"].([]string)[0])
	zhtest.AssertEqual(t, "tenant-a", original["profile"].(map[string]any)["tenant"])
}

func TestJWTAuth_ValidatorWithoutStore(t *testing.T) {
	handler := New(Config{
		Validator: validatorFunc(func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject:    "user123",
				JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
			}, nil
		}),
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		zhtest.AssertEqual(t, "user123", GetClaims(r).Subject())
		w.WriteHeader(http.StatusOK)
	}))

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, protectedRequest("valid-token"))
	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
}

func TestRefreshTokenHandler_SplitInterfaces(t *testing.T) {
	generated := 0
	revoked := false

	cfg := Config{
		Validator: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				return map[string]any{
					JWTClaimSubject:    "user-1",
					JWTClaimType:       TokenTypeRefresh,
					JWTClaimJWTID:      "old-jti",
					JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
				}, nil
			},
		},
		Generator: &mockTokenStore{
			generateFunc: func(_ context.Context, claims JWTClaims, tokenType TokenType, _ time.Duration) (string, error) {
				generated++
				zhtest.AssertNotEmpty(t, claims.(map[string]any)[JWTClaimJWTID].(string))
				if tokenType == AccessToken {
					return "new-access-token", nil
				}
				return "new-refresh-token", nil
			},
		},
		Revoker: &mockTokenStore{
			revokeFunc: func(context.Context, map[string]any) error {
				revoked = true
				return nil
			},
		},
	}

	handler := RefreshTokenHandler(cfg)
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"valid-refresh-token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	zhtest.AssertEqual(t, 2, generated)
	zhtest.AssertTrue(t, revoked)
}

func TestGenerateAccessToken_NilClaims(t *testing.T) {
	var received map[string]any
	cfg := Config{
		Generator: generatorFunc(func(_ context.Context, claims JWTClaims, tokenType TokenType, _ time.Duration) (string, error) {
			zhtest.AssertEqual(t, AccessToken, tokenType)
			got, ok := claims.(map[string]any)
			zhtest.AssertTrue(t, ok)
			received = got
			return "token", nil
		}),
	}

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	token, err := GenerateAccessToken(req, nil, cfg)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "token", token)
	zhtest.AssertNotNil(t, received)
	zhtest.AssertNotEmpty(t, received[JWTClaimJWTID].(string))
	_, hasExp := received[JWTClaimExpiration]
	zhtest.AssertTrue(t, hasExp)
}

func TestGenerateAccessToken_RejectsUnsupportedClaims(t *testing.T) {
	cfg := Config{
		Generator: generatorFunc(func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
			t.Fatal("generator must not be called for unsupported claims")
			return "", nil
		}),
	}
	req := httptest.NewRequest(http.MethodPost, "/", nil)

	tests := []struct {
		name   string
		claims JWTClaims
	}{
		{name: "non-map claims", claims: "not-a-map"},
		{name: "value type cannot hold exp", claims: map[string]string{"sub": "user123"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := GenerateAccessToken(req, tt.claims, cfg)
			zhtest.AssertError(t, err)
		})
	}
}

func TestRefreshTokenHandler_PreservesCustomClaims(t *testing.T) {
	var accessClaims, refreshClaims map[string]any
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject:    "user-1",
				JWTClaimType:       TokenTypeRefresh,
				JWTClaimJWTID:      "old-jti",
				JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
				JWTClaimIssuer:     "issuer-a",
				JWTClaimAudience:   []string{"api", "admin"},
				JWTClaimScope:      "read write",
				"roles":            []string{"admin"},
				"tenant":           "tenant-a",
				"custom":           map[string]any{"tier": "gold"},
			}, nil
		},
		generateFunc: func(_ context.Context, claims JWTClaims, tokenType TokenType, _ time.Duration) (string, error) {
			m, ok := claims.(map[string]any)
			zhtest.AssertTrue(t, ok)
			if tokenType == AccessToken {
				accessClaims = m
				return "new-access-token", nil
			}
			refreshClaims = m
			return "new-refresh-token", nil
		},
	}

	handler := RefreshTokenHandler(Config{
		Store:           store,
		AccessTokenTTL:  15 * time.Minute,
		RefreshTokenTTL: 7 * 24 * time.Hour,
	})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"valid-refresh-token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertEqual(t, http.StatusOK, rr.Code)

	zhtest.AssertNotNil(t, accessClaims)
	zhtest.AssertNotNil(t, refreshClaims)

	for _, claims := range []map[string]any{accessClaims, refreshClaims} {
		zhtest.AssertEqual(t, "user-1", claims[JWTClaimSubject])
		zhtest.AssertEqual(t, "issuer-a", claims[JWTClaimIssuer])
		zhtest.AssertEqual(t, "read write", claims[JWTClaimScope])
		zhtest.AssertEqual(t, "tenant-a", claims["tenant"])

		aud, ok := claims[JWTClaimAudience].([]string)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, 2, len(aud))

		roles, ok := claims["roles"].([]string)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "admin", roles[0])

		custom, ok := claims["custom"].(map[string]any)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "gold", custom["tier"])

		_, hasExp := claims[JWTClaimExpiration]
		zhtest.AssertTrue(t, hasExp)
	}

	zhtest.AssertFalse(t, accessClaims[JWTClaimJWTID] == "old-jti")
	zhtest.AssertFalse(t, refreshClaims[JWTClaimJWTID] == "old-jti")
	zhtest.AssertEqual(t, accessClaims[JWTClaimJWTID], refreshClaims[JWTClaimJWTID])
	_, hasType := accessClaims[JWTClaimType]
	zhtest.AssertFalse(t, hasType)
	zhtest.AssertEqual(t, TokenTypeRefresh, refreshClaims[JWTClaimType])
}

func TestRefreshTokenHandler_RefreshClaimsHook(t *testing.T) {
	var accessClaims map[string]any
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject:    "old-user",
				JWTClaimType:       TokenTypeRefresh,
				JWTClaimJWTID:      "old-jti",
				JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
				"roles":            []string{"reader"},
			}, nil
		},
		generateFunc: func(_ context.Context, claims JWTClaims, tokenType TokenType, _ time.Duration) (string, error) {
			if tokenType == AccessToken {
				accessClaims = claims.(map[string]any)
			}
			return "token", nil
		},
	}

	handler := RefreshTokenHandler(Config{
		Store: store,
		RefreshClaims: func(_ context.Context, claims map[string]any) (map[string]any, error) {
			zhtest.AssertEqual(t, "old-user", claims[JWTClaimSubject])
			return map[string]any{
				JWTClaimSubject: "fresh-user",
				"roles":         []string{"admin"},
				"tenant":        "tenant-b",
				"plan":          "enterprise",
			}, nil
		},
	})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"valid-refresh-token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertEqual(t, http.StatusOK, rr.Code)

	zhtest.AssertNotNil(t, accessClaims)
	zhtest.AssertEqual(t, "fresh-user", accessClaims[JWTClaimSubject])
	zhtest.AssertEqual(t, "tenant-b", accessClaims["tenant"])
	zhtest.AssertEqual(t, "enterprise", accessClaims["plan"])
	roles, ok := accessClaims["roles"].([]string)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, 1, len(roles))
	zhtest.AssertEqual(t, "admin", roles[0])
}

func TestRefreshTokenHandler_RefreshClaimsHookErrorDoesNotConsume(t *testing.T) {
	generated := false
	revoked := false
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject:    "user-1",
				JWTClaimType:       TokenTypeRefresh,
				JWTClaimJWTID:      "old-jti",
				JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
			}, nil
		},
		generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
			generated = true
			return "token", nil
		},
		revokeFunc: func(context.Context, map[string]any) error {
			revoked = true
			return nil
		},
	}

	handler := RefreshTokenHandler(Config{
		Store: store,
		RefreshClaims: func(context.Context, map[string]any) (map[string]any, error) {
			return nil, errors.New("claims lookup failed")
		},
	})

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"valid-refresh-token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)
	zhtest.AssertFalse(t, generated)
	zhtest.AssertFalse(t, revoked)
}

func TestRefreshTokenHandler_RequiresExpiration(t *testing.T) {
	generated := false
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject: "user-1",
				JWTClaimType:    TokenTypeRefresh,
				JWTClaimJWTID:   "old-jti",
			}, nil
		},
		generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
			generated = true
			return "token", nil
		},
		skipExpirationInjection: true,
	}

	handler := RefreshTokenHandler(Config{Store: store})
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"valid-refresh-token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
	zhtest.AssertFalse(t, generated)
}

func TestLogoutTokenHandler_RevokesAccessToken(t *testing.T) {
	store := NewHS256Store([]byte("this-is-a-32-byte-secret-key-for-tests!!"), HS256Config{})
	cfg := Config{
		Store:           store,
		AccessTokenTTL:  time.Minute,
		RefreshTokenTTL: time.Hour,
	}
	generateReq := httptest.NewRequest(http.MethodPost, "/", nil)
	claims := HS256Claims{
		JWTClaimSubject: "user-1",
		JWTClaimJWTID:   "pair-jti",
	}

	accessToken, err := GenerateAccessToken(generateReq, claims, cfg)
	zhtest.AssertNoError(t, err)
	refreshToken, err := GenerateRefreshToken(generateReq, claims, cfg)
	zhtest.AssertNoError(t, err)

	authHandler := New(Config{Store: store})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	rr := httptest.NewRecorder()
	authHandler.ServeHTTP(rr, protectedRequest(accessToken))
	zhtest.AssertEqual(t, http.StatusOK, rr.Code)

	logoutReq := httptest.NewRequest(
		http.MethodPost,
		"/auth/logout",
		strings.NewReader(`{"refresh_token":"`+refreshToken+`"}`),
	)
	logoutReq.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr = httptest.NewRecorder()
	LogoutTokenHandler(cfg).ServeHTTP(rr, logoutReq)
	zhtest.AssertEqual(t, http.StatusNoContent, rr.Code)

	rr = httptest.NewRecorder()
	authHandler.ServeHTTP(rr, protectedRequest(accessToken))
	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
}

func TestHS256Store_GenerateRequiresExpiration(t *testing.T) {
	store := NewHS256Store([]byte("this-is-a-32-byte-secret-key-for-tests!!"), HS256Config{})
	ctx := context.Background()

	_, err := store.Generate(ctx, HS256Claims{"sub": "user-1"}, AccessToken, 0)
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "missing exp claim")

	exp := time.Now().Add(time.Hour).Unix()
	token, err := store.Generate(ctx, HS256Claims{
		"sub": "user-1",
		"exp": exp,
	}, AccessToken, 0)
	zhtest.AssertNoError(t, err)
	_, err = store.Validate(ctx, token)
	zhtest.AssertNoError(t, err)
}

func TestHS256Store_GenerateNamedMapClaims(t *testing.T) {
	store := NewHS256Store(
		[]byte("this-is-a-32-byte-secret-key-for-tests!!"),
		HS256Config{Issuer: "issuer-a"},
	)
	claims := customMapClaims{
		JWTClaimSubject:    "user-1",
		JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
	}

	token, err := store.Generate(context.Background(), claims, AccessToken, 0)
	zhtest.AssertNoError(t, err)

	_, err = store.Validate(context.Background(), token)
	zhtest.AssertNoError(t, err)

	// The generator must not mutate the caller's named map.
	_, hasIssuer := claims[JWTClaimIssuer]
	zhtest.AssertFalse(t, hasIssuer)
	_, hasIssuedAt := claims[JWTClaimIssuedAt]
	zhtest.AssertFalse(t, hasIssuedAt)
}
