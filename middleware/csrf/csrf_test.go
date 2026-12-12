package csrf

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

var testHMACKey = []byte("test-key-for-csrf-middleware-32!!")

func TestCSRF_MissingHMACKeyPanics(t *testing.T) {
	defer func() {
		r := recover()
		zhtest.AssertNotNil(t, r)
		msg, ok := r.(string)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertTrue(t, strings.Contains(msg, "HMACKey is required"))
	}()

	// This should panic
	_ = New()
}

func TestCSRF_ValidateTokenFormat(t *testing.T) {
	validToken, err := generateToken(testHMACKey)
	zhtest.AssertNoError(t, err)

	tests := []struct {
		name     string
		token    string
		expected bool
	}{
		{
			name:     "valid token",
			token:    validToken,
			expected: true,
		},
		{
			name:     "invalid base64",
			token:    "!!!invalid-base64!!!",
			expected: false,
		},
		{
			name:     "too short",
			token:    base64.RawURLEncoding.EncodeToString([]byte("short")),
			expected: false,
		},
		{
			name:     "empty string",
			token:    "",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := validateTokenFormat(tt.token)
			zhtest.AssertEqual(t, tt.expected, result)
		})
	}
}

func TestCSRF_DefaultValues(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Test with explicit zero values to trigger default code paths
	csrf := New(Config{
		HMACKey:         testHMACKey,
		CookieName:      "",
		CookiePath:      "",
		TokenLookup:     "",
		ExcludedMethods: nil,
		ExcludedPaths:   nil,
	})(handler)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()

	csrf.ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).Status(http.StatusOK)

	// Verify defaults were applied by checking cookie
	cookies := rr.Result().Cookies()
	var csrfCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			csrfCookie = c
			break
		}
	}

	zhtest.AssertNotNil(t, csrfCookie)
	zhtest.AssertEqual(t, "/", csrfCookie.Path)
	zhtest.AssertEqual(t, 86400, csrfCookie.MaxAge)
}

func TestCSRF_SessionCookie(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{
		HMACKey:      testHMACKey,
		CookieMaxAge: new(0),
	})(handler)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	cookies := rr.Result().Cookies()
	var csrfCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			csrfCookie = c
			break
		}
	}

	zhtest.AssertNotNil(t, csrfCookie)
	zhtest.AssertEqual(t, 0, csrfCookie.MaxAge)
}

func TestCSRF_TokenGeneration(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := Get(r)
		zhtest.AssertNotEmpty(t, token)
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{HMACKey: testHMACKey})(handler)

	// GET request should generate token
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()

	csrf.ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).Status(http.StatusOK)

	// Check cookie was set
	cookies := rr.Result().Cookies()
	var csrfCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			csrfCookie = c
			break
		}
	}

	zhtest.AssertNotNil(t, csrfCookie)
	zhtest.AssertTrue(t, csrfCookie.HttpOnly)
	zhtest.AssertTrue(t, csrfCookie.Secure)
	zhtest.AssertEqual(t, http.SameSiteStrictMode, csrfCookie.SameSite)
	zhtest.AssertEqual(t, "/", csrfCookie.Path)
}

func TestCSRF_ValidToken(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("success"))
	})

	csrf := New(Config{HMACKey: testHMACKey})(handler)

	// First, get a CSRF token via GET
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	// Extract cookie
	cookies := rr1.Result().Cookies()
	var token string
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			token = c.Value
			break
		}
	}

	zhtest.AssertNotEmpty(t, token)

	// Now make POST request with token
	req2 := httptest.NewRequest(http.MethodPost, "/", nil)
	req2.Header.Set(httpx.HeaderXCSRFToken, token)
	req2.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})

	rr2 := httptest.NewRecorder()
	csrf.ServeHTTP(rr2, req2)

	zhtest.AssertWith(t, rr2).
		Status(http.StatusOK).
		Body("success")
}

func TestCSRF_InvalidToken(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{HMACKey: testHMACKey})(handler)

	// Make POST request with invalid token - test JSON response
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(httpx.HeaderXCSRFToken, "invalid-token")
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "invalid-token"})

	rr := httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).
		Status(http.StatusForbidden).
		IsProblemDetail().
		ProblemDetailTitle("Forbidden")

	// Test JSON response without Accept header (defaults to JSON)
	req = httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(httpx.HeaderXCSRFToken, "invalid-token")
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "invalid-token"})

	rr = httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).
		Status(http.StatusForbidden).
		Header(httpx.HeaderContentType, "application/problem+json")
}

func TestCSRF_MissingToken(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{HMACKey: testHMACKey})(handler)

	// Make POST request without token
	req := httptest.NewRequest(http.MethodPost, "/", nil)

	rr := httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).Status(http.StatusForbidden)
}

func TestCSRF_MismatchedTokens(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{HMACKey: testHMACKey})(handler)

	// First, get a valid CSRF token via GET
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	cookies := rr1.Result().Cookies()
	var validToken string
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			validToken = c.Value
			break
		}
	}

	// Make POST request with different token in header vs cookie
	req2 := httptest.NewRequest(http.MethodPost, "/", nil)
	req2.Header.Set(httpx.HeaderXCSRFToken, validToken)
	req2.AddCookie(&http.Cookie{Name: "csrf_token", Value: "different-token"})

	rr2 := httptest.NewRecorder()
	csrf.ServeHTTP(rr2, req2)

	zhtest.AssertWith(t, rr2).Status(http.StatusForbidden)
}

func TestCSRF_ExcludedMethods(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{HMACKey: testHMACKey})(handler)

	excludedMethods := []string{http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace}

	for _, method := range excludedMethods {
		req := httptest.NewRequest(method, "/", nil)
		rr := httptest.NewRecorder()

		csrf.ServeHTTP(rr, req)

		zhtest.AssertWith(t, rr).Status(http.StatusOK)
	}
}

func TestCSRF_ExcludedPaths(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{
		HMACKey:       testHMACKey,
		ExcludedPaths: []string{"/api/webhook", "/public/"},
	})(handler)

	// Test exact path match
	req1 := httptest.NewRequest(http.MethodPost, "/api/webhook", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	zhtest.AssertWith(t, rr1).Status(http.StatusOK)

	// Test prefix path match
	req2 := httptest.NewRequest(http.MethodPost, "/public/something", nil)
	rr2 := httptest.NewRecorder()
	csrf.ServeHTTP(rr2, req2)

	zhtest.AssertWith(t, rr2).Status(http.StatusOK)

	// Test non-excluded path (should require token)
	req3 := httptest.NewRequest(http.MethodPost, "/api/other", nil)
	rr3 := httptest.NewRecorder()
	csrf.ServeHTTP(rr3, req3)

	zhtest.AssertWith(t, rr3).Status(http.StatusForbidden)
}

func TestCSRF_CustomErrorHandler(t *testing.T) {
	customHandler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"custom csrf error"}`))
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{
		HMACKey:      testHMACKey,
		ErrorHandler: customHandler,
	})(handler)

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	rr := httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).
		Status(http.StatusForbidden).
		Header(httpx.HeaderContentType, "application/json").
		BodyContains("custom csrf error")
}

func TestCSRF_FormTokenLookup(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{
		HMACKey:     testHMACKey,
		TokenLookup: "form:csrf_token",
	})(handler)

	// Get token
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	cookies := rr1.Result().Cookies()
	var token string
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			token = c.Value
			break
		}
	}

	// POST with token in form
	formData := url.Values{}
	formData.Set("csrf_token", token)

	req2 := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(formData.Encode()))
	req2.Header.Set(httpx.HeaderContentType, "application/x-www-form-urlencoded")
	req2.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})

	rr2 := httptest.NewRecorder()
	csrf.ServeHTTP(rr2, req2)

	zhtest.AssertWith(t, rr2).Status(http.StatusOK)
}

func TestCSRF_MultipartFormTokenLookup(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{
		HMACKey:     testHMACKey,
		TokenLookup: "form:csrf_token",
	})(handler)

	// Get token
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	cookies := rr1.Result().Cookies()
	var token string
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			token = c.Value
			break
		}
	}

	// Build multipart form with token
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("csrf_token", token)
	_ = writer.WriteField("message", "hello")
	_ = writer.Close()

	req2 := httptest.NewRequest(http.MethodPost, "/", &body)
	req2.Header.Set(httpx.HeaderContentType, writer.FormDataContentType())
	req2.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})

	rr2 := httptest.NewRecorder()
	csrf.ServeHTTP(rr2, req2)

	zhtest.AssertWith(t, rr2).Status(http.StatusOK)
}

func TestCSRF_QueryTokenLookup(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{
		HMACKey:     testHMACKey,
		TokenLookup: "query:csrf_token",
	})(handler)

	// Get token
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	cookies := rr1.Result().Cookies()
	var token string
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			token = c.Value
			break
		}
	}

	// POST with token in query string
	req2 := httptest.NewRequest(http.MethodPost, "/?csrf_token="+token, nil)
	req2.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})

	rr2 := httptest.NewRecorder()
	csrf.ServeHTTP(rr2, req2)

	zhtest.AssertWith(t, rr2).Status(http.StatusOK)
}

func TestCSRF_CustomCookieOptions(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{
		HMACKey:        testHMACKey,
		CookieName:     "custom_csrf",
		CookieMaxAge:   new(3600),
		CookieDomain:   "example.com",
		CookiePath:     "/api",
		CookieSecure:   new(false),
		CookieSameSite: http.SameSiteLaxMode,
	})(handler)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()

	csrf.ServeHTTP(rr, req)

	cookies := rr.Result().Cookies()
	var csrfCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "custom_csrf" {
			csrfCookie = c
			break
		}
	}

	zhtest.AssertNotNil(t, csrfCookie)
	zhtest.AssertEqual(t, 3600, csrfCookie.MaxAge)
	zhtest.AssertEqual(t, "example.com", csrfCookie.Domain)
	zhtest.AssertEqual(t, "/api", csrfCookie.Path)
	zhtest.AssertFalse(t, csrfCookie.Secure)
	zhtest.AssertEqual(t, http.SameSiteLaxMode, csrfCookie.SameSite)
}

func TestCSRF_TokenReusedOnMutation(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{HMACKey: testHMACKey})(handler)

	// Get initial token
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	token1 := cookieValue(rr1, "csrf_token")
	zhtest.AssertNotEmpty(t, token1)

	// A validated mutation reuses the token instead of rotating it, so other
	// tabs and in-flight forms that share the cookie jar stay valid.
	for range 2 {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.Header.Set(httpx.HeaderXCSRFToken, token1)
		req.AddCookie(&http.Cookie{Name: "csrf_token", Value: token1})

		rr := httptest.NewRecorder()
		csrf.ServeHTTP(rr, req)

		zhtest.AssertEqual(t, http.StatusOK, rr.Code)
		zhtest.AssertEqual(t, "", cookieValue(rr, "csrf_token"))
	}
}

func TestCSRF_GetCSRFToken(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := Get(r)
		_, _ = w.Write([]byte(token))
	})

	csrf := New(Config{HMACKey: testHMACKey})(handler)

	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.Serve(csrf, req)

	// Should have a non-empty token in response body
	token := w.Body.String()
	zhtest.AssertNotEmpty(t, token)

	// Verify it's a valid base64 token
	data, err := base64.RawURLEncoding.DecodeString(token)
	zhtest.AssertNoError(t, err)

	// Should be 32 bytes token + 32 bytes HMAC
	expectedLen := defaultTokenLength + sha256.Size
	zhtest.AssertEqual(t, expectedLen, len(data))
}

func TestCSRF_NoTokenInContext(t *testing.T) {
	// Direct request without CSRF middleware
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	token := Get(req)
	zhtest.AssertEmpty(t, token)
}

func TestCSRF_InvalidBase64Token(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{HMACKey: testHMACKey})(handler)

	// Make POST request with invalid base64 token
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(httpx.HeaderXCSRFToken, "!!!invalid-base64!!!")
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "!!!invalid-base64!!!"})

	rr := httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).Status(http.StatusForbidden)
}

func TestCSRF_TokenWithWrongSignature(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Use a specific HMAC key
	hmacKey := []byte("test-key-for-csrf-middleware-32!")
	csrf := New(Config{HMACKey: hmacKey})(handler)

	// Get valid token
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	cookies := rr1.Result().Cookies()
	var validToken string
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			validToken = c.Value
			break
		}
	}

	// Create a different middleware with different key
	hmacKey2 := []byte("different-key-for-testing-32-bytes!!")
	csrf2 := New(Config{HMACKey: hmacKey2})(handler)

	// Try to use token from first middleware with second middleware
	req2 := httptest.NewRequest(http.MethodPost, "/", nil)
	req2.Header.Set(httpx.HeaderXCSRFToken, validToken)
	req2.AddCookie(&http.Cookie{Name: "csrf_token", Value: validToken})

	rr2 := httptest.NewRecorder()
	csrf2.ServeHTTP(rr2, req2)

	// Should fail because HMAC key is different
	zhtest.AssertWith(t, rr2).Status(http.StatusForbidden)
}

func TestCSRF_CustomExcludedMethods(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Only exclude PUT, not GET
	csrf := New(Config{
		HMACKey:         testHMACKey,
		ExcludedMethods: []string{http.MethodPut},
	})(handler)

	// GET without token should return 403 (not excluded)
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	zhtest.AssertWith(t, rr1).Status(http.StatusForbidden)

	// PUT should be excluded and work without token
	req2 := httptest.NewRequest(http.MethodPut, "/", nil)
	rr2 := httptest.NewRecorder()
	csrf.ServeHTTP(rr2, req2)

	zhtest.AssertWith(t, rr2).Status(http.StatusOK)
}

func TestCSRF_EmptyCookieValue(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{HMACKey: testHMACKey})(handler)

	// POST with empty cookie value
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(httpx.HeaderXCSRFToken, "some-token")
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: ""})

	rr := httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).Status(http.StatusForbidden)
}

func TestCSRF_InvalidTokenFormatRegeneration(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{HMACKey: testHMACKey})(handler)

	// GET request with invalid token format cookie should regenerate
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "invalid-base64-token"})

	rr := httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).Status(http.StatusOK)

	// Should have set a new valid cookie
	cookies := rr.Result().Cookies()
	var newCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			newCookie = c
			break
		}
	}

	zhtest.AssertNotNil(t, newCookie)
}

func TestCSRF_DefaultTokenLookup(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Use malformed token lookup to trigger default case
	csrf := New(Config{
		HMACKey:     testHMACKey,
		TokenLookup: "malformed",
	})(handler)

	// Get token
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	cookies := rr1.Result().Cookies()
	var token string
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			token = c.Value
			break
		}
	}

	// POST with token in X-CSRF-Token header (default lookup)
	req2 := httptest.NewRequest(http.MethodPost, "/", nil)
	req2.Header.Set(httpx.HeaderXCSRFToken, token)
	req2.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})

	rr2 := httptest.NewRecorder()
	csrf.ServeHTTP(rr2, req2)

	// Should succeed because malformed lookup defaults to header:X-CSRF-Token
	zhtest.AssertWith(t, rr2).Status(http.StatusOK)
}

func TestCSRF_UnknownTokenLookupSource(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Use unknown source to trigger default case in extractToken
	csrf := New(Config{
		HMACKey:     testHMACKey,
		TokenLookup: "unknown:token",
	})(handler)

	// Get token
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	cookies := rr1.Result().Cookies()
	var token string
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			token = c.Value
			break
		}
	}

	// POST - should fail because unknown source defaults to header lookup
	// but we're not providing the header
	req2 := httptest.NewRequest(http.MethodPost, "/", nil)
	req2.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})

	rr2 := httptest.NewRecorder()
	csrf.ServeHTTP(rr2, req2)

	// Should fail because token not in header
	zhtest.AssertWith(t, rr2).Status(http.StatusForbidden)
}

func TestCSRF_FormParseError(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{
		HMACKey:     testHMACKey,
		TokenLookup: "form:csrf_token",
	})(handler)

	// Get token first
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	cookies := rr1.Result().Cookies()
	var token string
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			token = c.Value
			break
		}
	}

	// POST with invalid form body (will cause ParseForm to fail)
	req2 := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("invalid%form"))
	req2.Header.Set(httpx.HeaderContentType, "application/x-www-form-urlencoded")
	req2.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})

	rr2 := httptest.NewRecorder()
	csrf.ServeHTTP(rr2, req2)

	// Should fail because form parsing fails
	zhtest.AssertWith(t, rr2).Status(http.StatusForbidden)
}

func TestCSRF_Metrics(t *testing.T) {
	reg := metrics.NewRegistry()
	mw := New(Config{HMACKey: testHMACKey})

	// Wrap with metrics middleware to provide registry in context
	metricsMw := metrics.NewMiddleware(metrics.Config{
		Registry:      reg,
		Enabled:       new(true),
		PathLabelFunc: func(p string) string { return p },
	})
	wrapped := metricsMw(mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	// POST without token should be rejected
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusForbidden, rr.Code)

	// Check metrics
	families := reg.Gather()
	var counter *metrics.MetricFamily
	for _, f := range families {
		if f.Name == "csrf_rejected_total" {
			counter = &f
			break
		}
	}
	zhtest.AssertNotNil(t, counter)
}

// TestCSRF_GenerateTokenErrorHandling verifies that generateToken can return an error
// and the error is properly handled by the middleware (fail closed security principle)
func TestCSRF_GenerateTokenErrorHandling(t *testing.T) {
	// Test that generateToken succeeds with valid key
	token, err := generateToken(testHMACKey)
	zhtest.AssertNoError(t, err)
	zhtest.AssertNotEmpty(t, token)

	// The function signature now returns (string, error) to handle rare cases
	// where crypto/rand.Read fails (e.g., system out of entropy).
	// When this happens, the middleware rejects the request rather than
	// returning an empty token, implementing fail-closed security.
}

// TestCSRF_TokenGenerationFailsClosed verifies that when token generation fails,
// the request is rejected and the token_generation_failed metric is incremented
func TestCSRF_TokenGenerationFailsClosed(t *testing.T) {
	reg := metrics.NewRegistry()

	// Inject a failing token generator
	failingGenerator := func(key []byte) (string, error) {
		return "", fmt.Errorf("simulated token generation failure")
	}

	mw := New(Config{
		HMACKey:        testHMACKey,
		TokenGenerator: failingGenerator,
	})

	// Wrap with metrics middleware to provide registry in context
	metricsMw := metrics.NewMiddleware(metrics.Config{
		Registry:      reg,
		Enabled:       new(true),
		PathLabelFunc: func(p string) string { return p },
	})
	wrapped := metricsMw(mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		zhtest.AssertFail(t, "handler should not be called when token generation fails")
	})))

	// Test GET request (excluded method) with failing token generation
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusForbidden, rr.Code)

	// Verify the metric was incremented
	families := reg.Gather()
	var found bool
	for _, f := range families {
		if f.Name == "csrf_rejected_total" {
			for _, m := range f.Metrics {
				if reason, ok := m.Labels["reason"]; ok && reason == "token_generation_failed" {
					found = true
					break
				}
			}
		}
	}
	zhtest.AssertTrue(t, found)
}

// TestCSRF_ValidMutationDoesNotGenerateToken verifies that a validated mutation
// reuses the existing token, so a failing generator cannot reject it.
func TestCSRF_ValidMutationDoesNotGenerateToken(t *testing.T) {
	validToken, err := generateToken(testHMACKey)
	zhtest.AssertNoError(t, err)

	generatorCalls := 0
	mw := New(Config{
		HMACKey: testHMACKey,
		TokenGenerator: func([]byte) (string, error) {
			generatorCalls++
			return "", fmt.Errorf("simulated token generation failure")
		},
	})

	called := false
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		zhtest.AssertEqual(t, validToken, Get(r))
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(httpx.HeaderXCSRFToken, validToken)
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: validToken})
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	zhtest.AssertTrue(t, called)
	zhtest.AssertEqual(t, 0, generatorCalls)
}

// TestCSRF_DefaultTokenGenerator verifies that when TokenGenerator is not set (nil),
// the default crypto-secure token generator is used
func TestCSRF_DefaultTokenGenerator(t *testing.T) {
	mw := New(Config{
		HMACKey:        testHMACKey,
		TokenGenerator: nil, // Explicitly nil to test default
	})

	// GET request should generate a token using the default generator
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()

	var tokenFromContext string
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenFromContext = Get(r)
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	zhtest.AssertNotEmpty(t, tokenFromContext)

	// Verify the cookie was set
	cookies := rr.Result().Cookies()
	var found bool
	for _, c := range cookies {
		if c.Name == "csrf_token" && c.Value != "" {
			found = true
			break
		}
	}
	zhtest.AssertTrue(t, found)
}

func TestCSRF_IncludedPaths(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{
		HMACKey:       testHMACKey,
		IncludedPaths: []string{"/api/", "/admin"},
	})(handler)

	// Test allowed path - should require token
	req1 := httptest.NewRequest(http.MethodPost, "/api/users", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	zhtest.AssertWith(t, rr1).Status(http.StatusForbidden)

	// Test non-allowed path - should skip CSRF
	req2 := httptest.NewRequest(http.MethodPost, "/public", nil)
	rr2 := httptest.NewRecorder()
	csrf.ServeHTTP(rr2, req2)

	zhtest.AssertWith(t, rr2).Status(http.StatusOK)
}

func TestCSRF_IncludedPathsWithWildcard(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{
		HMACKey:       testHMACKey,
		IncludedPaths: []string{"/api/*"},
	})(handler)

	// Test wildcard path - should require token
	req1 := httptest.NewRequest(http.MethodPost, "/api/anything", nil)
	rr1 := httptest.NewRecorder()
	csrf.ServeHTTP(rr1, req1)

	zhtest.AssertWith(t, rr1).Status(http.StatusForbidden)

	// Test non-matching path - should skip CSRF
	req2 := httptest.NewRequest(http.MethodPost, "/other", nil)
	rr2 := httptest.NewRecorder()
	csrf.ServeHTTP(rr2, req2)

	zhtest.AssertWith(t, rr2).Status(http.StatusOK)
}

func TestCSRF_BothExcludedAndIncludedPathsPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			zhtest.AssertFail(t, "expected panic when both ExcludedPaths and IncludedPaths are set")
		}
	}()

	_ = New(Config{
		HMACKey:       testHMACKey,
		ExcludedPaths: []string{"/health"},
		IncludedPaths: []string{"/api"},
	})
}

func TestCSRF_TokenResponseHeader(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	const header = "X-CSRF-Token"
	csrf := New(Config{
		HMACKey:             testHMACKey,
		TokenResponseHeader: header,
	})(handler)

	// A safe request issues a token in both the cookie and the header.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	token := rr.Header().Get(header)
	zhtest.AssertNotEmpty(t, token)
	zhtest.AssertEqual(t, token, cookieValue(rr, "csrf_token"))

	// A validated mutation reuses the token and returns it in the header.
	req = httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(httpx.HeaderXCSRFToken, token)
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})
	rr = httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	zhtest.AssertEqual(t, token, rr.Header().Get(header))
	zhtest.AssertEqual(t, "", cookieValue(rr, "csrf_token"))
}

func TestCSRF_TokenResponseHeaderOnRejection(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	const header = "X-CSRF-Token"
	csrf := New(Config{
		HMACKey:             testHMACKey,
		TokenResponseHeader: header,
	})(handler)

	// A rejected mutation with no cookie or token still returns a usable token
	// so the client can retry instead of making a separate safe request.
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	rr := httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusForbidden, rr.Code)
	token := rr.Header().Get(header)
	zhtest.AssertNotEmpty(t, token)
	zhtest.AssertEqual(t, token, cookieValue(rr, "csrf_token"))
	zhtest.AssertTrue(t, compareTokens(token, token, testHMACKey))

	// A stale request token is rejected, but the valid cookie token is
	// mirrored back so another tab can resynchronize.
	req = httptest.NewRequest(http.MethodPost, "/", nil)
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})
	req.Header.Set(httpx.HeaderXCSRFToken, "stale")
	rr = httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusForbidden, rr.Code)
	zhtest.AssertEqual(t, token, rr.Header().Get(header))
}

func TestCSRF_SafeRequestReissuesCookieAfterKeyRotation(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	const header = "X-CSRF-Token"
	csrf := New(Config{
		HMACKey:             testHMACKey,
		TokenResponseHeader: header,
	})(handler)

	oldKey := []byte("old-key-for-csrf-middleware-32!!!")
	oldToken, err := generateToken(oldKey)
	zhtest.AssertNoError(t, err)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: oldToken})
	rr := httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	// The cookie no longer verifies with the current key, so it is replaced
	// instead of being mirrored for another 24 hours.
	token := rr.Header().Get(header)
	zhtest.AssertNotEmpty(t, token)
	zhtest.AssertNotEqual(t, oldToken, token)
	zhtest.AssertEqual(t, token, cookieValue(rr, "csrf_token"))
	zhtest.AssertTrue(t, compareTokens(token, token, testHMACKey))
}

func TestCSRF_ErrorTokenGenerationFailure(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	const header = "X-CSRF-Token"
	csrf := New(Config{
		HMACKey:             testHMACKey,
		TokenResponseHeader: header,
		TokenGenerator: func([]byte) (string, error) {
			return "", errors.New("generator failed")
		},
	})(handler)

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	rr := httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusForbidden, rr.Code)
	zhtest.AssertEqual(t, "", rr.Header().Get(header))
}

func TestCSRF_TokenResponseHeaderDisabledByDefault(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := New(Config{HMACKey: testHMACKey})(handler)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	csrf.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, "", rr.Header().Get("X-CSRF-Token"))
}

func cookieValue(rr *httptest.ResponseRecorder, name string) string {
	for _, c := range rr.Result().Cookies() {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

func TestCSRF_FormLookupIgnoresQuery(t *testing.T) {
	token, err := generateToken(testHMACKey)
	zhtest.AssertNoError(t, err)

	mw := New(Config{
		HMACKey:     testHMACKey,
		TokenLookup: "form:_csrf",
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// A token supplied only in the query string must not satisfy the form
	// lookup.
	req := httptest.NewRequest(http.MethodPost, "/?_csrf="+url.QueryEscape(token), strings.NewReader(""))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationFormURLEncoded)
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})
	rr := httptest.NewRecorder()
	mw.ServeHTTP(rr, req)
	zhtest.AssertEqual(t, http.StatusForbidden, rr.Code)

	// The same token in the request body is accepted.
	body := url.Values{"_csrf": {token}}.Encode()
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationFormURLEncoded)
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})
	rr = httptest.NewRecorder()
	mw.ServeHTTP(rr, req)
	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
}

func TestCSRF_ShortHMACKeyPanics(t *testing.T) {
	zhtest.AssertPanicContains(t, func() {
		_ = New(Config{HMACKey: []byte("too-short")})
	}, "at least 32 bytes")
}

func TestCSRF_NegativeMaxFormSizePanics(t *testing.T) {
	zhtest.AssertPanicContains(t, func() {
		_ = New(Config{HMACKey: testHMACKey, MaxFormSize: -1})
	}, "MaxFormSize")
}

// countingReader tracks how many bytes the middleware reads from a form body.
type countingReader struct {
	remaining int64
	read      int64
}

func (r *countingReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	n := min(int64(len(p)), r.remaining)
	for i := range n {
		p[i] = 'a'
	}
	r.remaining -= n
	r.read += n
	return int(n), nil
}

func TestCSRF_FormLookupBoundsBody(t *testing.T) {
	const maxFormSize = 1024
	body := &countingReader{remaining: 1 << 20}

	mw := New(Config{
		HMACKey:     testHMACKey,
		TokenLookup: "form:_csrf",
		MaxFormSize: maxFormSize,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/", body)
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationFormURLEncoded)
	rr := httptest.NewRecorder()
	mw.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusForbidden, rr.Code)
	// MaxBytesReader reads at most one byte past the limit to detect overflow.
	zhtest.AssertTrue(t, body.read <= maxFormSize+1)
}

func TestCSRF_CustomTokenGeneratorAndValidator(t *testing.T) {
	const customToken = "custom-token-value"
	generator := func([]byte) (string, error) {
		return customToken, nil
	}
	validator := func(cookieToken, requestToken string, _ []byte) bool {
		return subtle.ConstantTimeCompare([]byte(cookieToken), []byte(requestToken)) == 1 &&
			strings.HasPrefix(cookieToken, "custom-")
	}

	mw := New(Config{
		HMACKey:        testHMACKey,
		TokenGenerator: generator,
		TokenValidator: validator,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// A safe request issues the custom token.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	mw.ServeHTTP(rr, req)
	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
	zhtest.AssertEqual(t, customToken, cookieValue(rr, "csrf_token"))

	// Matching cookie and request token pass the custom validator.
	req = httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(httpx.HeaderXCSRFToken, customToken)
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: customToken})
	rr = httptest.NewRecorder()
	mw.ServeHTTP(rr, req)
	zhtest.AssertEqual(t, http.StatusOK, rr.Code)

	// A token the custom validator rejects is still rejected.
	req = httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(httpx.HeaderXCSRFToken, "not-custom")
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: customToken})
	rr = httptest.NewRecorder()
	mw.ServeHTTP(rr, req)
	zhtest.AssertEqual(t, http.StatusForbidden, rr.Code)
}
