package jwtauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestJWTAuth_MissingToken(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{"sub": "user123"}, nil
		},
	}

	middleware := New(Config{
		Store: store,
	})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Test JSON response
	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)

	var errResp AuthError
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &errResp))

	// Test plain text response
	req = httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertContains(t, rr.Header().Get(httpx.HeaderContentType), "application/problem+json")
}

func TestJWTAuth_InvalidToken(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return nil, errors.New("invalid token")
		},
	}

	middleware := New(Config{
		Store: store,
	})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Test JSON response
	reg := metrics.NewRegistry()
	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAuthorization, "Bearer invalid-token")
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	req = req.WithContext(metrics.WithRegistry(req.Context(), reg))
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)

	var errResp AuthError
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &errResp))

	// Verify the metric was incremented with "invalid" label
	found := false
	for _, family := range reg.Gather() {
		if family.Name == "jwt_auth_requests_total" {
			for _, m := range family.Metrics {
				if m.Labels["result"] == "invalid" && m.Counter == 1 {
					found = true
					break
				}
			}
		}
	}
	zhtest.AssertTrue(t, found)

	// Test plain text response
	req = httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAuthorization, "Bearer invalid-token")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertContains(t, rr.Header().Get(httpx.HeaderContentType), "application/problem+json")
}

func TestJWTAuth_Success(t *testing.T) {
	expectedClaims := map[string]any{
		"sub":   "user123",
		"scope": "read write",
	}

	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return expectedClaims, nil
		},
	}

	middleware := New(Config{
		Store: store,
	})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jwt := GetClaims(r)
		zhtest.AssertNotNil(t, jwt.Raw())

		token := GetToken(r)
		zhtest.AssertEqual(t, "valid-token", token)

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("success"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAuthorization, "Bearer valid-token")
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	zhtest.AssertEqual(t, "success", strings.TrimSpace(rr.Body.String()))
}

func TestJWTAuth_ExcludedPath(t *testing.T) {
	middleware := New(Config{
		ExcludedPaths: []string{"/health"},
		Validator: validatorFunc(func(context.Context, string) (JWTClaims, error) {
			return nil, errors.New("invalid token")
		}),
	})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	tests := []struct {
		path       string
		wantStatus int
	}{
		{"/health", http.StatusOK},
		{"/api/protected", http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)
			zhtest.AssertEqual(t, tt.wantStatus, rr.Code)
		})
	}
}

func TestJWTAuth_ExcludedMethod(t *testing.T) {
	middleware := New(Config{
		ExcludedMethods: []string{http.MethodHead},
		Validator: validatorFunc(func(context.Context, string) (JWTClaims, error) {
			return nil, errors.New("invalid token")
		}),
	})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	tests := []struct {
		method     string
		wantStatus int
	}{
		{http.MethodHead, http.StatusOK},
		{http.MethodOptions, http.StatusOK},
		{http.MethodGet, http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/api/protected", nil)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)
			zhtest.AssertEqual(t, tt.wantStatus, rr.Code)
		})
	}
}

func TestJWTAuth_RequiredClaims(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{
				"sub": "user123",
			}, nil
		},
	}

	middleware := New(Config{
		Store:          store,
		RequiredClaims: []string{"sub", "iss"},
	})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Test JSON response
	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAuthorization, "Bearer valid-token")
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
	zhtest.AssertEqual(t, `Bearer error="invalid_token"`, rr.Header().Get(httpx.HeaderWWWAuthenticate))

	var errResp AuthError
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &errResp))

	// Test plain text response
	req = httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAuthorization, "Bearer valid-token")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertContains(t, rr.Header().Get(httpx.HeaderContentType), "application/problem+json")
}

func TestJWTAuth_CustomErrorHandler(t *testing.T) {
	customHandler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte(`{"error":"custom error"}`))
	}

	middleware := New(Config{
		ErrorHandler: customHandler,
		Validator: validatorFunc(func(context.Context, string) (JWTClaims, error) {
			return nil, errors.New("invalid token")
		}),
	})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusTeapot, rr.Code)
}

func TestJWTAuth_OnSuccess(t *testing.T) {
	successCalled := false
	var receivedClaims JWTClaims
	var callbackClaims JWTClaims
	var callbackToken string

	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{"sub": "user123"}, nil
		},
	}

	middleware := New(Config{
		Store: store,
		OnSuccess: func(r *http.Request, claims JWTClaims) {
			successCalled = true
			receivedClaims = claims
			callbackClaims = GetClaims(r).Raw()
			callbackToken = GetToken(r)
		},
	})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAuthorization, "Bearer valid-token")
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertTrue(t, successCalled)
	zhtest.AssertNotNil(t, receivedClaims)
	zhtest.AssertNotNil(t, callbackClaims)
	zhtest.AssertEqual(t, "valid-token", callbackToken)
}

func TestJWTAuth_NewRequiresValidator(t *testing.T) {
	zhtest.AssertPanicContains(t, func() {
		_ = New(Config{})
	}, "Validator or Store is required")
}

func TestJWTAuth_ErrorValueIsCopied(t *testing.T) {
	var details []string
	store := &mockTokenStore{
		validateFunc: func(context.Context, string) (JWTClaims, error) {
			return nil, errors.New("invalid token")
		},
	}

	middleware := New(Config{
		Store: store,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request) {
			if err := GetError(r); err != nil {
				details = append(details, err.Detail)
				err.Detail = "mutated by handler"
			}
			w.WriteHeader(http.StatusUnauthorized)
		},
	})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))

	for range 2 {
		req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
		req.Header.Set(httpx.HeaderAuthorization, "Bearer invalid-token")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
	}

	zhtest.AssertEqual(t, 2, len(details))
	zhtest.AssertEqual(t, errInvalidToken.Detail, details[0])
	zhtest.AssertEqual(t, errInvalidToken.Detail, details[1])
}

func TestJWTAuth_RevokedToken(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{"sub": "user123"}, nil
		},
		isRevoked: true,
	}

	middleware := New(Config{
		Store: store,
	})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Test JSON response
	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAuthorization, "Bearer revoked-token")
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)

	var errResp AuthError
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &errResp))

	// Test plain text response
	req = httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAuthorization, "Bearer revoked-token")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertContains(t, rr.Header().Get(httpx.HeaderContentType), "application/problem+json")
}

func TestJWTAuth_RefreshTokenAsAccessToken(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{
				"sub":  "user123",
				"type": TokenTypeRefresh,
			}, nil
		},
	}

	middleware := New(Config{
		Store: store,
	})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Test JSON response
	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAuthorization, "Bearer refresh-token")
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)

	var errResp AuthError
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &errResp))

	// Test plain text response
	req = httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAuthorization, "Bearer refresh-token")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertContains(t, rr.Header().Get(httpx.HeaderContentType), "application/problem+json")
}

func TestJWTAuth_Metrics(t *testing.T) {
	reg := metrics.NewRegistry()
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			if token == "valid-token" {
				return map[string]any{"sub": "user123"}, nil
			}
			return nil, errors.New("invalid token")
		},
	}
	mw := New(Config{
		Store: store,
	})

	// Wrap with metrics middleware to provide registry in context
	metricsMw := metrics.NewMiddleware(metrics.Config{
		Registry:      reg,
		Enabled:       new(true),
		PathLabelFunc: func(p string) string { return p },
	})
	wrapped := metricsMw(mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	// Request without token
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rr1 := httptest.NewRecorder()
	wrapped.ServeHTTP(rr1, req1)
	zhtest.AssertEqual(t, http.StatusUnauthorized, rr1.Code)

	// Request with valid token
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderAuthorization, "Bearer valid-token")
	rr2 := httptest.NewRecorder()
	wrapped.ServeHTTP(rr2, req2)
	zhtest.AssertEqual(t, http.StatusOK, rr2.Code)

	// Check metrics
	families := reg.Gather()
	var counter *metrics.MetricFamily
	for _, f := range families {
		if f.Name == "jwt_auth_requests_total" {
			counter = &f
			break
		}
	}
	zhtest.AssertNotNil(t, counter)

	// Should have metrics for both valid and invalid
	results := make(map[string]int)
	for _, m := range counter.Metrics {
		results[m.Labels["result"]]++
	}
	zhtest.AssertEqual(t, 1, results["missing"])
	zhtest.AssertEqual(t, 1, results["valid"])
}

// Test for IsRevoked error path in New middleware
func TestJWTAuth_IsRevokedCheckError(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{"sub": "user123"}, nil
		},
		isRevokedFunc: func(ctx context.Context, claims map[string]any) (bool, error) {
			return false, errors.New("database connection failed")
		},
	}

	middleware := New(Config{
		Store: store,
	})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Test JSON response
	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAuthorization, "Bearer valid-token")
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)

	var errResp AuthError
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &errResp))
	zhtest.AssertContains(t, errResp.Title, "Token Revocation Check Failed")

	// Test plain text response
	req = httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set(httpx.HeaderAuthorization, "Bearer valid-token")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	zhtest.AssertContains(t, rr.Header().Get(httpx.HeaderContentType), "application/problem+json")
}

func TestJWTAuth_IncludedPaths(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{"sub": "user123"}, nil
		},
	}

	mw := New(Config{
		Store:         store,
		IncludedPaths: []string{"/api/admin", "/api/private/"},
	})

	tests := []struct {
		name       string
		path       string
		token      string
		wantStatus int
	}{
		{"allowed path with token", "/api/admin", "valid-token", http.StatusOK},
		{"allowed path without token", "/api/admin", "", http.StatusUnauthorized},
		{"allowed prefix path with token", "/api/private/data", "valid-token", http.StatusOK},
		{"allowed prefix path without token", "/api/private/data", "", http.StatusUnauthorized},
		{"non-allowed path with token", "/public", "valid-token", http.StatusOK},
		{"non-allowed path without token", "/public", "", http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			if tt.token != "" {
				req.Header.Set(httpx.HeaderAuthorization, "Bearer "+tt.token)
			}
			rr := httptest.NewRecorder()
			mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.wantStatus, rr.Code)
		})
	}
}

func TestJWTAuth_BothExcludedAndIncludedPathsPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = New(Config{
			Store:         &mockTokenStore{},
			ExcludedPaths: []string{"/health"},
			IncludedPaths: []string{"/api"},
		})
	})
}

func TestJWTAuth_WithCookieExtractor(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			if token == "cookie-token" {
				return map[string]any{"sub": "user123"}, nil
			}
			return nil, errors.New("invalid token")
		},
	}

	mw := New(Config{
		Store:     store,
		Extractor: CookieExtractor("jwt_token"),
	})

	t.Run("valid cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: "jwt_token", Value: "cookie-token"})
		rr := httptest.NewRecorder()

		var claims Claims
		mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims = GetClaims(r)
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(rr, req)

		zhtest.AssertEqual(t, http.StatusOK, rr.Code)
		zhtest.AssertEqual(t, "user123", claims.Subject())
	})

	t.Run("missing cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()

		mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(rr, req)

		zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
	})
}

func TestJWTAuth_WithHeaderOrCookieExtractor(t *testing.T) {
	store := &mockTokenStore{
		validateFunc: func(ctx context.Context, token string) (JWTClaims, error) {
			return map[string]any{"sub": "user123"}, nil
		},
	}

	mw := New(Config{
		Store:     store,
		Extractor: HeaderOrCookieExtractor("jwt_token"),
	})

	t.Run("header auth works", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer header-token")
		rr := httptest.NewRecorder()

		mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(rr, req)

		zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	})

	t.Run("cookie auth works when no header", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: "jwt_token", Value: "cookie-token"})
		rr := httptest.NewRecorder()

		mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(rr, req)

		zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	})
}

func TestNew_SetsDefaultExtractor(t *testing.T) {
	cfg := Config{}.withDefaults()
	if cfg.Extractor == nil {
		t.Fatal("default extractor is nil")
	}
}
