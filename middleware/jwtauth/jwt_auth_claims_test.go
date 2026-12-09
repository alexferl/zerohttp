package jwtauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/zhtest"
)

func TestGetJWTClaims_NotSet(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	jwt := GetClaims(req)
	zhtest.AssertNil(t, jwt.Raw())
}

func TestGetJWTToken(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := GetToken(r)
		zhtest.AssertEqual(t, "my-token", token)
		w.WriteHeader(http.StatusOK)
	})

	ctx := context.WithValue(context.Background(), TokenContextKey, "my-token")
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
}

func TestGetJWTError(t *testing.T) {
	err := &AuthError{
		Type:   "test-error",
		Title:  "Test Error",
		Status: http.StatusUnauthorized,
		Detail: "test detail",
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := GetError(r)
		zhtest.AssertEqual(t, err, got)
		w.WriteHeader(http.StatusOK)
	})

	ctx := context.WithValue(context.Background(), ErrorContextKey, err)
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
}

func TestGetJWTClaimsSubject(t *testing.T) {
	tests := []struct {
		name     string
		claims   JWTClaims
		expected string
	}{
		{
			name:     "has subject",
			claims:   map[string]any{"sub": "user123"},
			expected: "user123",
		},
		{
			name:     "missing subject",
			claims:   map[string]any{},
			expected: "",
		},
		{
			name:     "nil claims",
			claims:   nil,
			expected: "",
		},
		{
			name:     "non-map claims",
			claims:   "not-a-map",
			expected: "",
		},
		{
			name:     "HS256Claims type",
			claims:   HS256Claims{"sub": "user123"},
			expected: "user123",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ClaimsContextKey, tt.claims)
			req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
			got := GetClaims(req).Subject()
			zhtest.AssertEqual(t, tt.expected, got)
		})
	}
}

func TestGetJWTClaimsIssuer(t *testing.T) {
	tests := []struct {
		name     string
		claims   JWTClaims
		expected string
	}{
		{
			name:     "has issuer",
			claims:   map[string]any{"iss": "my-issuer"},
			expected: "my-issuer",
		},
		{
			name:     "missing issuer",
			claims:   map[string]any{},
			expected: "",
		},
		{
			name:     "nil claims",
			claims:   nil,
			expected: "",
		},
		{
			name:     "non-map claims",
			claims:   "not-a-map",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ClaimsContextKey, tt.claims)
			req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
			got := GetClaims(req).Issuer()
			zhtest.AssertEqual(t, tt.expected, got)
		})
	}
}

func TestGetJWTClaimsAudience(t *testing.T) {
	tests := []struct {
		name     string
		claims   JWTClaims
		expected []string
	}{
		{
			name:     "has audience string",
			claims:   map[string]any{"aud": "my-audience"},
			expected: []string{"my-audience"},
		},
		{
			name:     "has audience array",
			claims:   map[string]any{"aud": []string{"aud1", "aud2"}},
			expected: []string{"aud1", "aud2"},
		},
		{
			name:     "has audience any array",
			claims:   map[string]any{"aud": []any{"aud1", "aud2"}},
			expected: []string{"aud1", "aud2"},
		},
		{
			name:     "missing audience",
			claims:   map[string]any{},
			expected: nil,
		},
		{
			name:     "nil claims",
			claims:   nil,
			expected: nil,
		},
		{
			name:     "non-map claims",
			claims:   "not-a-map",
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ClaimsContextKey, tt.claims)
			req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
			got := GetClaims(req).Audience()
			zhtest.AssertTrue(t, slicesEqual(got, tt.expected))
		})
	}
}

func TestGetJWTClaimsJTI(t *testing.T) {
	tests := []struct {
		name     string
		claims   JWTClaims
		expected string
	}{
		{
			name:     "has jti",
			claims:   map[string]any{"jti": "token-id-123"},
			expected: "token-id-123",
		},
		{
			name:     "missing jti",
			claims:   map[string]any{},
			expected: "",
		},
		{
			name:     "nil claims",
			claims:   nil,
			expected: "",
		},
		{
			name:     "non-map claims",
			claims:   "not-a-map",
			expected: "",
		},
		{
			name:     "HS256Claims type",
			claims:   HS256Claims{"jti": "token-id-456"},
			expected: "token-id-456",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ClaimsContextKey, tt.claims)
			req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
			got := GetClaims(req).JTI()
			zhtest.AssertEqual(t, tt.expected, got)
		})
	}
}

func TestGetJWTClaimsScopes(t *testing.T) {
	tests := []struct {
		name     string
		claims   JWTClaims
		expected []string
	}{
		{
			name:     "space-separated scopes",
			claims:   map[string]any{"scope": "read write delete"},
			expected: []string{"read", "write", "delete"},
		},
		{
			name:     "string slice scopes",
			claims:   map[string]any{"scope": []string{"read", "write"}},
			expected: []string{"read", "write"},
		},
		{
			name:     "any slice scopes",
			claims:   map[string]any{"scope": []any{"read", "write"}},
			expected: []string{"read", "write"},
		},
		{
			name:     "missing scope",
			claims:   map[string]any{},
			expected: nil,
		},
		{
			name:     "empty scope string",
			claims:   map[string]any{"scope": ""},
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ClaimsContextKey, tt.claims)
			req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
			scopes := GetClaims(req).Scopes()
			zhtest.AssertEqual(t, len(tt.expected), len(scopes))
			for i := range scopes {
				zhtest.AssertEqual(t, tt.expected[i], scopes[i])
			}
		})
	}
}

func TestJWTClaims_HasScope(t *testing.T) {
	claims := map[string]any{"scope": "read write admin"}
	ctx := context.WithValue(context.Background(), ClaimsContextKey, claims)
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)

	jwt := GetClaims(req)
	zhtest.AssertTrue(t, jwt.HasScope("read"))
	zhtest.AssertTrue(t, jwt.HasScope("write"))
	zhtest.AssertTrue(t, jwt.HasScope("admin"))
	zhtest.AssertFalse(t, jwt.HasScope("delete"))
}

func TestJWTClaims_HasScope_NoClaims(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	jwt := GetClaims(req)
	zhtest.AssertFalse(t, jwt.HasScope("read"))
}

func TestJWTAuthError(t *testing.T) {
	err := &AuthError{
		Type:   "test-error",
		Title:  "Test Error",
		Status: http.StatusBadRequest,
		Detail: "something went wrong",
	}

	zhtest.AssertEqual(t, "something went wrong", err.Error())
}

func TestGetJWTClaimsExpiration(t *testing.T) {
	now := time.Now()
	expUnix := now.Add(15 * time.Minute).Unix()

	tests := []struct {
		name     string
		claims   JWTClaims
		expected time.Time
	}{
		{
			name:     "float64 exp",
			claims:   map[string]any{"exp": float64(expUnix)},
			expected: time.Unix(expUnix, 0),
		},
		{
			name:     "int64 exp",
			claims:   map[string]any{"exp": expUnix},
			expected: time.Unix(expUnix, 0),
		},
		{
			name:     "missing exp",
			claims:   map[string]any{},
			expected: time.Time{},
		},
		{
			name:     "nil claims",
			claims:   nil,
			expected: time.Time{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ClaimsContextKey, tt.claims)
			req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
			got := GetClaims(req).Expiration()
			zhtest.AssertTrue(t, got.Equal(tt.expected))
		})
	}
}

func TestAddExpirationToClaims(t *testing.T) {
	ttl := 15 * time.Minute
	before := time.Now()

	claims := map[string]any{"sub": "user123"}
	result := addExpirationToClaims(claims, ttl)

	resultMap, ok := result.(map[string]any)
	zhtest.AssertTrue(t, ok)

	zhtest.AssertEqual(t, "user123", resultMap["sub"])

	exp, ok := resultMap["exp"].(int64)
	zhtest.AssertTrue(t, ok)

	after := time.Now().Add(ttl)
	zhtest.AssertTrue(t, exp >= before.Add(ttl).Unix() && exp <= after.Unix())

	_, exists := claims["exp"]
	zhtest.AssertFalse(t, exists)
}

func TestAddTypeToClaims(t *testing.T) {
	claims := map[string]any{"sub": "user123"}
	result := addTypeToClaims(claims, "refresh")

	resultMap, ok := result.(map[string]any)
	zhtest.AssertTrue(t, ok)

	zhtest.AssertEqual(t, "refresh", resultMap["type"])

	_, exists := claims["type"]
	zhtest.AssertFalse(t, exists)
}

func TestHasClaim(t *testing.T) {
	claims := map[string]any{"sub": "user123", "iss": "test"}

	zhtest.AssertTrue(t, hasClaim(claims, "sub"))
	zhtest.AssertTrue(t, hasClaim(claims, "iss"))
	zhtest.AssertFalse(t, hasClaim(claims, "aud"))

	// Test with HS256Claims type
	hsClaims := HS256Claims{"sub": "user123", "iss": "test"}
	zhtest.AssertTrue(t, hasClaim(hsClaims, "sub"))
	zhtest.AssertTrue(t, hasClaim(hsClaims, "iss"))
	zhtest.AssertFalse(t, hasClaim(hsClaims, "aud"))
}

// Define a custom map type to simulate jwt.MapClaims from golang-jwt/jwt
type customMapClaims map[string]any

func TestHasClaim_CustomMapType(t *testing.T) {
	// Test with custom map type (like jwt.MapClaims)
	claims := customMapClaims{"sub": "user123", "iss": "test"}

	zhtest.AssertTrue(t, hasClaim(claims, "sub"))
	zhtest.AssertTrue(t, hasClaim(claims, "iss"))
	zhtest.AssertFalse(t, hasClaim(claims, "aud"))
}

func TestGetStringClaim(t *testing.T) {
	tests := []struct {
		name     string
		claims   JWTClaims
		key      string
		expected string
	}{
		{
			name:     "string value",
			claims:   map[string]any{"sub": "user123"},
			key:      "sub",
			expected: "user123",
		},
		{
			name:     "string slice first value",
			claims:   map[string]any{"aud": []string{"aud1", "aud2"}},
			key:      "aud",
			expected: "aud1",
		},
		{
			name:     "any slice first value",
			claims:   map[string]any{"aud": []any{"aud1", "aud2"}},
			key:      "aud",
			expected: "aud1",
		},
		{
			name:     "missing key",
			claims:   map[string]any{},
			key:      "sub",
			expected: "",
		},
		{
			name:     "non-map claims",
			claims:   "not-a-map",
			key:      "sub",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := getStringClaim(tt.claims, tt.key)
			zhtest.AssertEqual(t, tt.expected, got)
		})
	}
}

func TestGetMapClaim(t *testing.T) {
	tests := []struct {
		name     string
		claims   JWTClaims
		key      string
		expected any
	}{
		{
			name:     "map[string]any",
			claims:   map[string]any{"sub": "user123"},
			key:      "sub",
			expected: "user123",
		},
		{
			name:     "custom map type",
			claims:   customMapClaims{"sub": "user456"},
			key:      "sub",
			expected: "user456",
		},
		{
			name:     "missing key",
			claims:   map[string]any{},
			key:      "sub",
			expected: nil,
		},
		{
			name:     "nil claims",
			claims:   nil,
			key:      "sub",
			expected: nil,
		},
		{
			name:     "non-map claims",
			claims:   "not-a-map",
			key:      "sub",
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := getMapClaim(tt.claims, tt.key)
			zhtest.AssertEqual(t, tt.expected, got)
		})
	}
}

func TestExtractStringValue(t *testing.T) {
	tests := []struct {
		name     string
		value    any
		expected string
	}{
		{name: "string", value: "hello", expected: "hello"},
		{name: "nil", value: nil, expected: ""},
		{name: "string slice", value: []string{"a", "b"}, expected: "a"},
		{name: "any slice", value: []any{"x", "y"}, expected: "x"},
		{name: "empty slice", value: []string{}, expected: ""},
		{name: "int", value: 42, expected: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractStringValue(tt.value)
			zhtest.AssertEqual(t, tt.expected, got)
		})
	}
}

func TestGetJWTClaims(t *testing.T) {
	claims := map[string]any{"sub": "user123"}
	ctx := context.WithValue(context.Background(), ClaimsContextKey, claims)
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)

	jwt := GetClaims(req)
	zhtest.AssertNotNil(t, jwt.Raw())

	// Compare by checking we can access the same data
	wrappedClaims, ok := jwt.Raw().(map[string]any)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "user123", wrappedClaims["sub"])

	// Test direct accessor
	zhtest.AssertEqual(t, "user123", jwt.Subject())
}

func TestClaimsWrapper_Subject(t *testing.T) {
	tests := []struct {
		name     string
		claims   JWTClaims
		expected string
	}{
		{
			name:     "has subject",
			claims:   map[string]any{"sub": "user123"},
			expected: "user123",
		},
		{
			name:     "missing subject",
			claims:   map[string]any{},
			expected: "",
		},
		{
			name:     "nil claims",
			claims:   nil,
			expected: "",
		},
		{
			name:     "HS256Claims",
			claims:   HS256Claims{"sub": "user456"},
			expected: "user456",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jwt := Claims{claims: tt.claims}
			got := jwt.Subject()
			zhtest.AssertEqual(t, tt.expected, got)
		})
	}
}

func TestClaimsWrapper_Issuer(t *testing.T) {
	claims := map[string]any{"iss": "my-issuer"}
	jwt := Claims{claims: claims}

	zhtest.AssertEqual(t, "my-issuer", jwt.Issuer())
}

func TestClaimsWrapper_Audience(t *testing.T) {
	claims := map[string]any{"aud": "my-audience"}
	jwt := Claims{claims: claims}

	zhtest.AssertTrue(t, slicesEqual(jwt.Audience(), []string{"my-audience"}))
}

func TestClaimsWrapper_Audience_Array(t *testing.T) {
	claims := map[string]any{"aud": []string{"aud1", "aud2"}}
	jwt := Claims{claims: claims}

	zhtest.AssertTrue(t, slicesEqual(jwt.Audience(), []string{"aud1", "aud2"}))
}

func TestClaimsWrapper_HasAudience(t *testing.T) {
	claims := map[string]any{"aud": []string{"aud1", "aud2"}}
	jwt := Claims{claims: claims}

	zhtest.AssertTrue(t, jwt.HasAudience("aud1"))
	zhtest.AssertTrue(t, jwt.HasAudience("aud2"))
	zhtest.AssertFalse(t, jwt.HasAudience("aud3"))
}

func TestClaimsWrapper_JTI(t *testing.T) {
	claims := map[string]any{"jti": "token-id-123"}
	jwt := Claims{claims: claims}

	zhtest.AssertEqual(t, "token-id-123", jwt.JTI())
}

func TestClaimsWrapper_Expiration(t *testing.T) {
	now := time.Now()
	expUnix := now.Add(time.Hour).Unix()

	tests := []struct {
		name     string
		claims   JWTClaims
		expected time.Time
	}{
		{
			name:     "float64 exp",
			claims:   map[string]any{"exp": float64(expUnix)},
			expected: time.Unix(expUnix, 0),
		},
		{
			name:     "int64 exp",
			claims:   map[string]any{"exp": expUnix},
			expected: time.Unix(expUnix, 0),
		},
		{
			name:     "missing exp",
			claims:   map[string]any{},
			expected: time.Time{},
		},
		{
			name:     "nil claims",
			claims:   nil,
			expected: time.Time{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jwt := Claims{claims: tt.claims}
			got := jwt.Expiration()
			zhtest.AssertTrue(t, got.Equal(tt.expected))
		})
	}
}

func TestClaimsWrapper_Scopes(t *testing.T) {
	tests := []struct {
		name     string
		claims   JWTClaims
		expected []string
	}{
		{
			name:     "space-separated",
			claims:   map[string]any{"scope": "read write delete"},
			expected: []string{"read", "write", "delete"},
		},
		{
			name:     "string slice",
			claims:   map[string]any{"scope": []string{"read", "write"}},
			expected: []string{"read", "write"},
		},
		{
			name:     "any slice",
			claims:   map[string]any{"scope": []any{"read", "write"}},
			expected: []string{"read", "write"},
		},
		{
			name:     "missing scope",
			claims:   map[string]any{},
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jwt := Claims{claims: tt.claims}
			got := jwt.Scopes()
			zhtest.AssertEqual(t, len(tt.expected), len(got))
			for i := range got {
				zhtest.AssertEqual(t, tt.expected[i], got[i])
			}
		})
	}
}

func TestClaimsWrapper_HasScope(t *testing.T) {
	claims := map[string]any{"scope": "read write admin"}
	jwt := Claims{claims: claims}

	zhtest.AssertTrue(t, jwt.HasScope("read"))
	zhtest.AssertTrue(t, jwt.HasScope("write"))
	zhtest.AssertTrue(t, jwt.HasScope("admin"))
	zhtest.AssertFalse(t, jwt.HasScope("delete"))
}

func TestClaimsWrapper_HasScope_NoClaims(t *testing.T) {
	jwt := Claims{claims: nil}
	zhtest.AssertFalse(t, jwt.HasScope("read"))
}

func TestGetJWTToken_NotSet(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	token := GetToken(req)
	zhtest.AssertEqual(t, "", token)
}

func TestGetJWTError_NotSet(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	err := GetError(req)
	zhtest.AssertNil(t, err)
}

func TestGetJWTError_NotJWTError(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	ctx := context.WithValue(req.Context(), ErrorContextKey, errors.New("some error"))
	err := GetError(req.WithContext(ctx))
	zhtest.AssertNil(t, err)
}

func TestExpiration_NonMapClaims(t *testing.T) {
	// Test with non-map claims type
	jwt := Claims{claims: "not a map"}
	exp := jwt.Expiration()
	zhtest.AssertTrue(t, exp.IsZero())
}

func TestExpiration_Int64(t *testing.T) {
	claims := map[string]any{"exp": int64(time.Now().Add(time.Hour).Unix())}
	jwt := Claims{claims: claims}
	exp := jwt.Expiration()
	zhtest.AssertFalse(t, exp.IsZero())
}

func TestScopes_NonMapClaims(t *testing.T) {
	jwt := Claims{claims: "not a map"}
	scopes := jwt.Scopes()
	zhtest.AssertNil(t, scopes)
}

func TestScopes_EmptyString(t *testing.T) {
	jwt := Claims{claims: map[string]any{"scope": ""}}
	scopes := jwt.Scopes()
	zhtest.AssertEqual(t, 0, len(scopes))
}

func TestDefaultJWTErrorHandler_NoError(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()

	// Call handler without setting error in context
	defaultJWTErrorHandler(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
}

func TestExtractBearerToken_NoBearer(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderAuthorization, "Basic abc123")

	token := extractBearerToken(req)
	zhtest.AssertEqual(t, "", token)
}

func TestExtractBearerToken_EmptyAuth(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	token := extractBearerToken(req)
	zhtest.AssertEqual(t, "", token)
}

func TestDeepCopyMap_Nil(t *testing.T) {
	result := deepCopyMap(nil)
	zhtest.AssertNil(t, result)
}

func TestDeepCopyMap_Nested(t *testing.T) {
	original := map[string]any{
		"user": map[string]any{
			"name": "alice",
			"tags": []any{"admin", "user"},
		},
	}

	copied := deepCopyMap(original)

	// Modify original
	original["user"].(map[string]any)["name"] = "bob"
	original["user"].(map[string]any)["tags"].([]any)[0] = "superadmin"

	// Check copy wasn't affected
	user := copied["user"].(map[string]any)
	zhtest.AssertEqual(t, "alice", user["name"])
	tags := user["tags"].([]any)
	zhtest.AssertEqual(t, "admin", tags[0])
}

func TestDeepCopySlice_Nil(t *testing.T) {
	result := deepCopySlice(nil)
	zhtest.AssertNil(t, result)
}

func TestAddExpirationToClaims_NonMap(t *testing.T) {
	claims := "not a map"
	result := addExpirationToClaims(claims, time.Hour)
	zhtest.AssertEqual(t, claims, result)
}

func TestAddTypeToClaims_NonMap(t *testing.T) {
	claims := "not a map"
	result := addTypeToClaims(claims, "refresh")
	zhtest.AssertEqual(t, claims, result)
}

// Test for getStringClaim with []any slice containing non-string elements
func TestGetStringClaim_AnySliceWithNonString(t *testing.T) {
	claims := map[string]any{
		"aud": []any{123, "aud2"}, // First element is not a string
	}

	result := getStringClaim(claims, "aud")
	zhtest.AssertEqual(t, "", result)

	// Test with empty []any slice
	claims2 := map[string]any{
		"aud": []any{},
	}

	result2 := getStringClaim(claims2, "aud")
	zhtest.AssertEqual(t, "", result2)
}

// Test for getStringClaim with reflection path for non-map claims
func TestGetStringClaim_ReflectionPath(t *testing.T) {
	// Use a custom map type that requires reflection
	claims := customMapClaims{
		"sub": "user123",
	}

	result := getStringClaim(claims, "sub")
	zhtest.AssertEqual(t, "user123", result)

	// Test missing key via reflection
	result2 := getStringClaim(claims, "missing")
	zhtest.AssertEqual(t, "", result2)
}

// Test for deepCopySlice with nested []any
func TestDeepCopySlice_NestedSlice(t *testing.T) {
	original := []any{
		"simple",
		[]any{"nested1", "nested2"},
		map[string]any{"key": "value"},
	}

	copied := deepCopySlice(original)

	// Modify original
	original[0] = "modified"
	original[1].([]any)[0] = "modified-nested"
	original[2].(map[string]any)["key"] = "modified-value"

	// Check copy wasn't affected
	zhtest.AssertEqual(t, "simple", copied[0])
	nested := copied[1].([]any)
	zhtest.AssertEqual(t, "nested1", nested[0])
	m := copied[2].(map[string]any)
	zhtest.AssertEqual(t, "value", m["key"])
}

// Test for addExpirationToClaims with HS256Claims
func TestAddExpirationToClaims_HS256Claims(t *testing.T) {
	ttl := 15 * time.Minute
	claims := HS256Claims{"sub": "user123"}

	result := addExpirationToClaims(claims, ttl)

	resultMap, ok := result.(HS256Claims)
	zhtest.AssertTrue(t, ok)

	zhtest.AssertEqual(t, "user123", resultMap["sub"])

	_, exists := resultMap["exp"]
	zhtest.AssertTrue(t, exists)

	// Original should not be modified
	_, exists = claims["exp"]
	zhtest.AssertFalse(t, exists)
}

// Test for addTypeToClaims with HS256Claims
func TestAddTypeToClaims_HS256Claims(t *testing.T) {
	claims := HS256Claims{"sub": "user123"}

	result := addTypeToClaims(claims, "refresh")

	resultMap, ok := result.(HS256Claims)
	zhtest.AssertTrue(t, ok)

	zhtest.AssertEqual(t, "refresh", resultMap["type"])

	// Original should not be modified
	_, exists := claims["type"]
	zhtest.AssertFalse(t, exists)
}

func TestHandleJWTError_DefaultHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()

	handleJWTError(rr, req, errInvalidToken, nil)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
}

func TestAddClaimMapTypes(t *testing.T) {
	type namedKey string
	type namedKeyMap map[namedKey]any
	type stringValueMap map[string]string
	type intKeyMap map[int]any

	t.Run("nil map[string]any", func(t *testing.T) {
		got := addClaim(map[string]any(nil), JWTClaimJWTID, "id")
		m, ok := got.(map[string]any)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "id", m[JWTClaimJWTID])
	})

	t.Run("nil HS256Claims", func(t *testing.T) {
		got := addClaim(HS256Claims(nil), JWTClaimJWTID, "id")
		m, ok := got.(HS256Claims)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "id", m[JWTClaimJWTID])
	})

	t.Run("named key type", func(t *testing.T) {
		claims := namedKeyMap{"sub": "user123"}
		got := addClaim(claims, JWTClaimJWTID, "id")
		m, ok := got.(namedKeyMap)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "id", m[JWTClaimJWTID])
		zhtest.AssertEqual(t, "user123", m["sub"])
		zhtest.AssertFalse(t, hasClaim(claims, JWTClaimJWTID))
	})

	t.Run("value type cannot hold value", func(t *testing.T) {
		claims := stringValueMap{"sub": "user123"}
		got := addClaim(claims, JWTClaimExpiration, int64(123))
		m, ok := got.(stringValueMap)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "user123", m["sub"])
		_, exists := m[JWTClaimExpiration]
		zhtest.AssertFalse(t, exists)
	})

	t.Run("non-map claims", func(t *testing.T) {
		got := addClaim("not-a-map", JWTClaimJWTID, "id")
		zhtest.AssertEqual(t, "not-a-map", got)
	})

	t.Run("non-string key map", func(t *testing.T) {
		claims := intKeyMap{1: "value"}
		got := addClaim(claims, JWTClaimJWTID, "id")
		m, ok := got.(intKeyMap)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "value", m[1])
	})
}
