package jwtauth

import (
	"container/heap"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/zhtest"
)

func TestHS256Validator_Success(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}

	generator := HS256Generator(secret, opts)
	validator := HS256Validator(secret, opts)

	// Generate a token
	claims := HS256Claims{
		"sub": "user123",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}

	token, err := generator(claims, AccessToken)
	zhtest.AssertNoError(t, err)

	// Validate the token
	validatedClaims, err := validator(token)
	zhtest.AssertNoError(t, err)

	hsClaims, ok := validatedClaims.(HS256Claims)
	zhtest.AssertTrue(t, ok)

	zhtest.AssertEqual(t, "user123", hsClaims["sub"])
}

func TestHS256Validator_InvalidSignature(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	wrongSecret := []byte("wrong-secret-that-is-32-bytes-long!!")
	opts := HS256Config{}

	generator := HS256Generator(secret, opts)

	// Generate a token with correct secret
	claims := HS256Claims{
		"sub": "user123",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}

	token, err := generator(claims, AccessToken)
	zhtest.AssertNoError(t, err)

	// Create validator with wrong secret
	wrongValidator := HS256Validator(wrongSecret, opts)

	_, err = wrongValidator(token)
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "invalid signature")
}

func TestHS256Validator_ExpiredToken(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}

	generator := HS256Generator(secret, opts)
	validator := HS256Validator(secret, opts)

	// Generate an expired token
	claims := HS256Claims{
		"sub": "user123",
		"exp": float64(time.Now().Add(-time.Hour).Unix()),
	}

	token, err := generator(claims, AccessToken)
	zhtest.AssertNoError(t, err)

	_, err = validator(token)
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "expired")
}

func TestHS256Validator_NotBefore(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}

	generator := HS256Generator(secret, opts)
	validator := HS256Validator(secret, opts)

	// Generate a token that is not yet valid
	claims := HS256Claims{
		"sub": "user123",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
		"nbf": float64(time.Now().Add(time.Hour).Unix()),
	}

	token, err := generator(claims, AccessToken)
	zhtest.AssertNoError(t, err)

	_, err = validator(token)
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "not yet valid")
}

func TestHS256Validator_InvalidFormat(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}

	validator := HS256Validator(secret, opts)

	// Invalid token format
	tests := []string{
		"invalid",
		"only.two.parts",
		"too.many.parts.here.now",
	}

	for _, token := range tests {
		_, err := validator(token)
		zhtest.AssertError(t, err)
	}
}

func TestHS256Validator_InvalidAlgorithm(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}

	validator := HS256Validator(secret, opts)

	// Token with unsupported algorithm (this is a manually crafted token header)
	// Header: {"alg":"RS256","typ":"JWT"}
	invalidToken := "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJ1c2VyMTIzIn0.invalid"

	_, err := validator(invalidToken)
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "unsupported algorithm")
}

func TestHS256Validator_ValidateIssuer(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{
		Issuer:         "my-app",
		ValidateIssuer: true,
	}

	generator := HS256Generator(secret, opts)
	validator := HS256Validator(secret, opts)

	// Generate a valid token
	claims := HS256Claims{
		"sub": "user123",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}

	token, err := generator(claims, AccessToken)
	zhtest.AssertNoError(t, err)

	// Should validate successfully (generator adds issuer)
	_, err = validator(token)
	zhtest.AssertNoError(t, err)

	// Test with wrong issuer
	wrongOpts := HS256Config{
		Issuer:         "wrong-app",
		ValidateIssuer: true,
	}
	wrongValidator := HS256Validator(secret, wrongOpts)

	_, err = wrongValidator(token)
	zhtest.AssertError(t, err)
}

func TestHS256Validator_ValidateAudience(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{
		Audience:         "my-api",
		ValidateAudience: true,
	}

	generator := HS256Generator(secret, opts)
	validator := HS256Validator(secret, opts)

	// Generate a valid token
	claims := HS256Claims{
		"sub": "user123",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}

	token, err := generator(claims, AccessToken)
	zhtest.AssertNoError(t, err)

	// Should validate successfully
	_, err = validator(token)
	zhtest.AssertNoError(t, err)

	// Test with wrong audience
	wrongOpts := HS256Config{
		Audience:         "wrong-api",
		ValidateAudience: true,
	}
	wrongValidator := HS256Validator(secret, wrongOpts)

	_, err = wrongValidator(token)
	zhtest.AssertError(t, err)
}

func TestHS256Generator_WithMapClaims(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{
		Issuer: "test-issuer",
	}

	generator := HS256Generator(secret, opts)

	// Use regular map[string]any instead of HS256Claims
	claims := map[string]any{
		"sub": "user123",
		"exp": time.Now().Add(time.Hour).Unix(),
	}

	token, err := generator(claims, AccessToken)
	zhtest.AssertNoError(t, err)

	// Token should have 3 parts
	parts := strings.Split(token, ".")
	zhtest.AssertEqual(t, 3, len(parts))
}

func TestHS256Generator_UnsupportedClaimsType(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}

	generator := HS256Generator(secret, opts)

	// Use unsupported claims type
	_, err := generator("not a map", AccessToken)
	zhtest.AssertError(t, err)
}

func TestGetHS256Subject(t *testing.T) {
	claims := HS256Claims{
		"sub": "user123",
	}

	sub := GetHS256Subject(claims)
	zhtest.AssertEqual(t, "user123", sub)

	// Test with non-HS256Claims
	sub = GetHS256Subject(map[string]any{"sub": "user456"})
	zhtest.AssertEqual(t, "", sub)
}

func TestGetHS256Expiration(t *testing.T) {
	expTime := time.Now().Add(time.Hour)
	claims := HS256Claims{
		"exp": float64(expTime.Unix()),
	}

	got := GetHS256Expiration(claims)
	zhtest.AssertEqual(t, time.Unix(expTime.Unix(), 0), got)

	// Test with non-HS256Claims
	got = GetHS256Expiration(map[string]any{"exp": float64(expTime.Unix())})
	zhtest.AssertTrue(t, got.IsZero())
}

func TestSignHS256(t *testing.T) {
	secret := []byte("my-secret")
	data := "header.payload"

	sig1 := signHS256(data, secret)
	sig2 := signHS256(data, secret)

	// Same input should produce same signature
	zhtest.AssertEqual(t, sig1, sig2)

	// Different secret should produce different signature
	otherSig := signHS256(data, []byte("other-secret"))
	zhtest.AssertNotEqual(t, sig1, otherSig)
}

// Tests for HS256TokenStore (TokenStore interface implementation)

func TestNewHS256TokenStore(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{
		Issuer:   "test-issuer",
		Audience: "test-audience",
	}

	store := NewHS256Store(secret, opts)
	zhtest.AssertNotNil(t, store)
}

func TestNewHS256TokenStore_ShortSecretPanics(t *testing.T) {
	zhtest.AssertPanicContains(t, func() {
		// This should panic - secret is only 13 bytes
		_ = NewHS256Store([]byte("short-secret"), HS256Config{})
	}, "HS256 secret must be at least 32 bytes")
}

func TestHS256TokenStore_Validate(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}
	store := NewHS256Store(secret, opts)

	// Generate a token first
	claims := HS256Claims{
		"sub": "user123",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}

	token, err := store.Generate(context.Background(), claims, AccessToken, 15*time.Minute)
	zhtest.AssertNoError(t, err)

	// Validate the token
	validatedClaims, err := store.Validate(context.Background(), token)
	zhtest.AssertNoError(t, err)

	hsClaims, ok := validatedClaims.(HS256Claims)
	zhtest.AssertTrue(t, ok)

	zhtest.AssertEqual(t, "user123", hsClaims["sub"])
}

func TestHS256TokenStore_Validate_InvalidToken(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}
	store := NewHS256Store(secret, opts)

	_, err := store.Validate(context.Background(), "invalid.token.here")
	zhtest.AssertError(t, err)
}

func TestHS256TokenStore_Generate(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{
		Issuer: "test-issuer",
	}
	store := NewHS256Store(secret, opts)

	claims := HS256Claims{
		"sub": "user123",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}

	token, err := store.Generate(context.Background(), claims, AccessToken, 15*time.Minute)
	zhtest.AssertNoError(t, err)

	// Token should have 3 parts
	parts := strings.Split(token, ".")
	zhtest.AssertEqual(t, 3, len(parts))
}

func TestHS256TokenStore_Generate_WithMapClaims(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}
	store := NewHS256Store(secret, opts)

	// Use regular map[string]any
	claims := map[string]any{
		"sub": "user123",
		"exp": time.Now().Add(time.Hour).Unix(),
	}

	token, err := store.Generate(context.Background(), claims, AccessToken, 15*time.Minute)
	zhtest.AssertNoError(t, err)

	// Token should have 3 parts
	parts := strings.Split(token, ".")
	zhtest.AssertEqual(t, 3, len(parts))
}

func TestHS256TokenStore_Generate_UnsupportedClaimsType(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}
	store := NewHS256Store(secret, opts)

	// Use unsupported claims type
	_, err := store.Generate(context.Background(), "not a map", AccessToken, 15*time.Minute)
	zhtest.AssertError(t, err)
}

func TestHS256TokenStore_GenerateSetsExpiryAndRefreshType(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	store := NewHS256Store(secret, HS256Config{})

	token, err := store.Generate(context.Background(), HS256Claims{"sub": "user123"}, RefreshToken, time.Minute)
	zhtest.AssertNoError(t, err)

	claims, err := store.Validate(context.Background(), token)
	zhtest.AssertNoError(t, err)

	hsClaims, ok := claims.(HS256Claims)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, TokenTypeRefresh, hsClaims[JWTClaimType])

	exp, ok := hsClaims[JWTClaimExpiration].(float64)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, int64(exp) > time.Now().Unix())
}

func TestHS256TokenStore_RejectsInvalidExpiryType(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	store := NewHS256Store(secret, HS256Config{})

	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user123","exp":"never"}`))
	signature := signHS256(header+"."+payload, secret)
	token := header + "." + payload + "." + signature

	_, err := store.Validate(context.Background(), token)
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "invalid exp claim")
}

func TestHS256TokenStore_RejectsTamperedSignature(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	store := NewHS256Store(secret, HS256Config{})

	token, err := store.Generate(context.Background(), HS256Claims{"sub": "user123"}, AccessToken, time.Minute)
	zhtest.AssertNoError(t, err)

	parts := strings.Split(token, ".")
	zhtest.AssertEqual(t, 3, len(parts))
	parts[2] = base64.RawURLEncoding.EncodeToString([]byte("not-a-real-signature"))
	_, err = store.Validate(context.Background(), strings.Join(parts, "."))
	zhtest.AssertError(t, err)
}

func TestHS256ShortSecretPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		NewHS256Store([]byte("short"), HS256Config{})
	})
	zhtest.AssertPanic(t, func() {
		HS256Validator([]byte("short"), HS256Config{})
	})
	zhtest.AssertPanic(t, func() {
		HS256Generator([]byte("short"), HS256Config{})
	})
}

func TestHS256TokenStore_Revoke(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	store := NewHS256Store(secret, HS256Config{})

	claims := HS256Claims{
		"sub": "user123",
		"jti": "token-id",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}
	zhtest.AssertNoError(t, store.Revoke(context.Background(), claims))

	revoked, err := store.IsRevoked(context.Background(), claims)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, revoked)
}

func TestHS256TokenStore_RevokeIgnoresExpiredAndIncompleteClaims(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	store := NewHS256Store(secret, HS256Config{})
	ctx := context.Background()

	for _, claims := range []HS256Claims{
		{"sub": "user123"},
		{"sub": "user123", "jti": "expired", "exp": float64(time.Now().Add(-time.Minute).Unix())},
	} {
		zhtest.AssertNoError(t, store.Revoke(ctx, claims))
		revoked, err := store.IsRevoked(ctx, claims)
		zhtest.AssertNoError(t, err)
		zhtest.AssertFalse(t, revoked)
	}
}

func TestHS256TokenStore_ZeroValueInitializesMap(t *testing.T) {
	ctx := context.Background()
	exp := float64(time.Now().Add(time.Hour).Unix())

	revokeStore := &HS256Store{}
	revokeClaims := HS256Claims{"sub": "user123", "jti": "revoked", "exp": exp}
	zhtest.AssertNoError(t, revokeStore.Revoke(ctx, revokeClaims))

	revoked, err := revokeStore.IsRevoked(ctx, revokeClaims)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, revoked)

	consumeStore := &HS256Store{}
	consumed, err := consumeStore.Consume(ctx, HS256Claims{"sub": "user123", "jti": "consumed", "exp": exp})
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, consumed)
}

func TestHS256RevocationHeap_PopLastEntry(t *testing.T) {
	h := hs256RevocationHeap{{key: "only", exp: time.Now()}}

	entry := heap.Pop(&h).(hs256RevocationEntry)
	zhtest.AssertEqual(t, "only", entry.key)
	zhtest.AssertTrue(t, h == nil)
}

func TestHS256TokenStore_Consume(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	store := NewHS256Store(secret, HS256Config{})
	ctx := context.Background()

	claims := HS256Claims{
		"sub": "user123",
		"jti": "token-id",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}

	consumed, err := store.Consume(ctx, claims)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, consumed)

	consumed, err = store.Consume(ctx, claims)
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, consumed)

	revoked, err := store.IsRevoked(ctx, claims)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, revoked)
}

func TestHS256TokenStore_ConsumeHandlesIncompleteClaims(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	store := NewHS256Store(secret, HS256Config{})
	ctx := context.Background()

	for _, claims := range []HS256Claims{
		{"sub": "user123"},
		{"exp": float64(time.Now().Add(time.Hour).Unix())},
	} {
		consumed, err := store.Consume(ctx, claims)
		zhtest.AssertFalse(t, consumed)
		zhtest.AssertTrue(t, errors.Is(err, ErrTokenNotConsumable))
	}

	// Expired tokens are rejected without the sentinel error.
	consumed, err := store.Consume(ctx, HS256Claims{
		"sub": "user123",
		"jti": "expired",
		"exp": float64(time.Now().Add(-time.Minute).Unix()),
	})
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, consumed)
}

func TestHS256TokenStore_ConsumeWithoutJTI(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	store := NewHS256Store(secret, HS256Config{})
	ctx := context.Background()
	claims := HS256Claims{
		"sub": "user123",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}

	consumed, err := store.Consume(ctx, claims)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, consumed)

	consumed, err = store.Consume(ctx, claims)
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, consumed)

	revoked, err := store.IsRevoked(ctx, claims)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, revoked)

	zhtest.AssertNoError(t, store.Revoke(ctx, claims))
}

func TestExpirationFromClaims(t *testing.T) {
	exp := time.Now().Truncate(time.Second)

	tests := []struct {
		name  string
		value any
	}{
		{"float64", float64(exp.Unix())},
		{"int64", exp.Unix()},
		{"int", int(exp.Unix())},
		{"json.Number integer", json.Number(fmt.Sprintf("%d", exp.Unix()))},
		{"json.Number float", json.Number(fmt.Sprintf("%d.0", exp.Unix()))},
		{"time.Time", exp},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := expirationFromClaims(map[string]any{"exp": tt.value})
			zhtest.AssertTrue(t, got.Equal(exp))
		})
	}

	zhtest.AssertTrue(t, expirationFromClaims(map[string]any{}).IsZero())
	zhtest.AssertTrue(t, expirationFromClaims(map[string]any{"exp": "not-a-number"}).IsZero())
}

func TestHS256TokenStore_RevokeDoesNotDuplicateMarkers(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	store := NewHS256Store(secret, HS256Config{})
	ctx := context.Background()
	exp := time.Now().Add(time.Hour).Truncate(time.Second)

	claims := HS256Claims{
		"sub": "user123",
		"jti": "shared",
		"exp": float64(exp.Unix()),
	}
	zhtest.AssertNoError(t, store.Revoke(ctx, claims))
	zhtest.AssertNoError(t, store.Revoke(ctx, claims))

	store.mu.RLock()
	entries := len(store.expirations)
	stored := store.revoked["jti:shared"]
	store.mu.RUnlock()
	zhtest.AssertEqual(t, 1, entries)
	zhtest.AssertTrue(t, stored.Equal(exp))

	// A shorter expiration must not replace the marker or add a heap entry.
	shorter := HS256Claims{
		"jti": "shared",
		"exp": float64(exp.Add(-time.Minute).Unix()),
	}
	zhtest.AssertNoError(t, store.Revoke(ctx, shorter))

	store.mu.RLock()
	entries = len(store.expirations)
	stored = store.revoked["jti:shared"]
	store.mu.RUnlock()
	zhtest.AssertEqual(t, 1, entries)
	zhtest.AssertTrue(t, stored.Equal(exp))

	// A later expiration extends the marker.
	longer := HS256Claims{
		"jti": "shared",
		"exp": float64(exp.Add(time.Hour).Unix()),
	}
	zhtest.AssertNoError(t, store.Revoke(ctx, longer))

	store.mu.RLock()
	stored = store.revoked["jti:shared"]
	entries = len(store.expirations)
	store.mu.RUnlock()
	zhtest.AssertTrue(t, stored.Equal(exp.Add(time.Hour)))
	// The extension pushes a new entry so the longer expiration can be pruned.
	zhtest.AssertEqual(t, 2, entries)
}

func TestHS256TokenStore_ConsumeExtendsLongestExpiration(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	store := NewHS256Store(secret, HS256Config{})
	ctx := context.Background()
	exp := time.Now().Add(time.Hour).Truncate(time.Second)

	short := HS256Claims{
		"sub": "user123",
		"jti": "shared",
		"exp": float64(exp.Add(-30 * time.Minute).Unix()),
	}
	consumed, err := store.Consume(ctx, short)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, consumed)

	long := HS256Claims{
		"sub": "user123",
		"jti": "shared",
		"exp": float64(exp.Unix()),
	}
	consumed, err = store.Consume(ctx, long)
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, consumed)

	store.mu.RLock()
	stored := store.revoked["jti:shared"]
	entries := len(store.expirations)
	store.mu.RUnlock()
	zhtest.AssertTrue(t, stored.Equal(exp))
	// The extension pushes a new entry; dropping it would leak the marker
	// because the stale short entry cannot delete the extended map value.
	zhtest.AssertEqual(t, 2, entries)

	// Once the short expiration passes, pruning drops the stale entry but
	// keeps the extended marker and its heap entry.
	store.mu.Lock()
	store.pruneLocked(exp.Add(-29 * time.Minute))
	entries = len(store.expirations)
	stored = store.revoked["jti:shared"]
	top := store.expirations[0].exp
	store.mu.Unlock()
	zhtest.AssertEqual(t, 1, entries)
	zhtest.AssertTrue(t, stored.Equal(exp))
	zhtest.AssertTrue(t, top.Equal(exp))
}

func TestHS256TokenStore_RevokeKeepsLongestExpiration(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	store := NewHS256Store(secret, HS256Config{})
	ctx := context.Background()
	key := "jti:shared"
	longExp := time.Now().Add(time.Hour).Truncate(time.Second)

	short := HS256Claims{
		"sub": "user123",
		"jti": "shared",
		"exp": float64(longExp.Add(-30 * time.Minute).Unix()),
	}
	long := HS256Claims{
		"sub": "user123",
		"jti": "shared",
		"exp": float64(longExp.Unix()),
	}

	zhtest.AssertNoError(t, store.Revoke(ctx, short))
	zhtest.AssertNoError(t, store.Revoke(ctx, long))

	store.mu.RLock()
	stored := store.revoked[key]
	store.mu.RUnlock()
	zhtest.AssertTrue(t, stored.Equal(longExp))
}

func TestHS256TokenStore_PrunesExpiredEntries(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	store := NewHS256Store(secret, HS256Config{})
	ctx := context.Background()

	exp := time.Now().Add(time.Second)
	for i := range 300 {
		claims := HS256Claims{
			"sub": "user123",
			"jti": fmt.Sprintf("token-%d", i),
			"exp": float64(exp.Unix()),
		}
		zhtest.AssertNoError(t, store.Revoke(ctx, claims))
	}

	time.Sleep(1200 * time.Millisecond)

	// The next write triggers pruning of every expired heap entry.
	fresh := HS256Claims{
		"sub": "user123",
		"jti": "fresh",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}
	zhtest.AssertNoError(t, store.Revoke(ctx, fresh))

	store.mu.RLock()
	size := len(store.revoked)
	store.mu.RUnlock()
	zhtest.AssertEqual(t, 1, size)
}

func TestHS256TokenStore_ConsumeIsAtomic(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	store := NewHS256Store(secret, HS256Config{})
	ctx := context.Background()
	claims := HS256Claims{
		"sub": "user123",
		"jti": "token-id",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}

	const callers = 20
	var wg sync.WaitGroup
	results := make(chan bool, callers)
	for range callers {
		wg.Go(func() {
			consumed, err := store.Consume(ctx, claims)
			if err != nil {
				t.Errorf("Consume: %v", err)
			}
			results <- consumed
		})
	}
	wg.Wait()
	close(results)

	winners := 0
	for consumed := range results {
		if consumed {
			winners++
		}
	}
	zhtest.AssertEqual(t, 1, winners)
}

func TestHS256TokenStore_RoundTrip(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{
		Issuer:   "test-issuer",
		Audience: "test-audience",
	}
	store := NewHS256Store(secret, opts)

	// Generate token
	claims := HS256Claims{
		"sub":   "user123",
		"scope": "read write",
		"exp":   float64(time.Now().Add(time.Hour).Unix()),
	}

	token, err := store.Generate(context.Background(), claims, AccessToken, 15*time.Minute)
	zhtest.AssertNoError(t, err)

	// Validate token
	validatedClaims, err := store.Validate(context.Background(), token)
	zhtest.AssertNoError(t, err)

	hsClaims, ok := validatedClaims.(HS256Claims)
	zhtest.AssertTrue(t, ok)

	// Check claims survived round trip
	zhtest.AssertEqual(t, "user123", hsClaims["sub"])
	zhtest.AssertEqual(t, "read write", hsClaims["scope"])

	// Issuer and audience should be added by generator
	zhtest.AssertEqual(t, "test-issuer", hsClaims["iss"])
	zhtest.AssertEqual(t, "test-audience", hsClaims["aud"])
}

func TestParseHS256Token_InvalidBase64(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}

	validator := HS256Validator(secret, opts)

	// Invalid base64 in header
	_, err := validator("!!!.eyJzdWIiOiJ1c2VyMTIzIn0.signature")
	zhtest.AssertError(t, err)
}

func TestParseHS256Token_InvalidHeaderJSON(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}

	validator := HS256Validator(secret, opts)

	// Valid base64 but invalid JSON
	invalidHeader := base64.RawURLEncoding.EncodeToString([]byte("not json"))
	token := invalidHeader + ".eyJzdWIiOiJ1c2VyMTIzIn0.signature"

	_, err := validator(token)
	zhtest.AssertError(t, err)
}

func TestParseHS256Token_InvalidPayloadBase64(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}

	validator := HS256Validator(secret, opts)

	// Valid header, invalid payload base64
	validHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	token := validHeader + ".!!!.signature"

	_, err := validator(token)
	zhtest.AssertError(t, err)
}

func TestParseHS256Token_InvalidPayloadJSON(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}

	validator := HS256Validator(secret, opts)

	// Valid header, invalid payload JSON
	validHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	invalidPayload := base64.RawURLEncoding.EncodeToString([]byte("not json"))
	token := validHeader + "." + invalidPayload + ".signature"

	_, err := validator(token)
	zhtest.AssertError(t, err)
}

func TestParseHS256Token_MissingAudience(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{
		Audience:         "my-api",
		ValidateAudience: true,
	}

	validator := HS256Validator(secret, opts)

	// Create a token manually without audience
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user123","exp":` + fmt.Sprintf("%d", time.Now().Add(time.Hour).Unix()) + `}`))
	signature := signHS256(header+"."+payload, secret)
	tokenWithoutAud := header + "." + payload + "." + signature

	_, err := validator(tokenWithoutAud)
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "audience")
}

func TestParseHS256Token_InvalidAudienceArray(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{
		Audience:         "my-api",
		ValidateAudience: true,
	}

	// Create a token with audience as array that doesn't contain expected audience
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user123","aud":["other-api"],"exp":` + fmt.Sprintf("%d", time.Now().Add(time.Hour).Unix()) + `}`))
	signature := signHS256(header+"."+payload, secret)
	token := header + "." + payload + "." + signature

	validator := HS256Validator(secret, opts)
	_, err := validator(token)
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "invalid audience")
}

func TestParseHS256Token_AudienceWrongFormat(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{
		Audience:         "my-api",
		ValidateAudience: true,
	}

	// Create a token with audience as number (invalid format)
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user123","aud":123,"exp":` + fmt.Sprintf("%d", time.Now().Add(time.Hour).Unix()) + `}`))
	signature := signHS256(header+"."+payload, secret)
	token := header + "." + payload + "." + signature

	validator := HS256Validator(secret, opts)
	_, err := validator(token)
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "invalid audience format")
}

func TestParseHS256Token_NoExpiration(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}

	generator := HS256Generator(secret, opts)

	// Tokens without exp cannot be generated.
	claims := HS256Claims{
		"sub": "user123",
	}
	_, err := generator(claims, AccessToken)
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "missing exp claim")

	// A hand-crafted token without exp cannot be validated either.
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user123"}`))
	signature := signHS256(header+"."+payload, secret)
	token := header + "." + payload + "." + signature

	validator := HS256Validator(secret, opts)
	_, err = validator(token)
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "missing exp claim")
}

func TestParseHS256Token_NoNotBefore(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}

	generator := HS256Generator(secret, opts)

	// Generate claims without nbf
	claims := HS256Claims{
		"sub": "user123",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}

	token, err := generator(claims, AccessToken)
	zhtest.AssertNoError(t, err)

	// Token without nbf should be valid
	validator := HS256Validator(secret, opts)
	validatedClaims, err := validator(token)
	zhtest.AssertNoError(t, err)
	zhtest.AssertNotNil(t, validatedClaims)
}

func TestGenerateHS256Token_NoIssuer(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{
		Issuer: "", // No issuer set
	}

	store := NewHS256Store(secret, opts)

	claims := HS256Claims{
		"sub": "user123",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}

	token, err := store.Generate(context.Background(), claims, AccessToken, 15*time.Minute)
	zhtest.AssertNoError(t, err)

	// Validate and check issuer wasn't added
	validatedClaims, err := store.Validate(context.Background(), token)
	zhtest.AssertNoError(t, err)

	hsClaims := validatedClaims.(HS256Claims)
	_, ok := hsClaims["iss"]
	zhtest.AssertFalse(t, ok)
}

func TestGenerateHS256Token_NoAudience(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{
		Audience: "", // No audience set
	}

	store := NewHS256Store(secret, opts)

	claims := HS256Claims{
		"sub": "user123",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}

	token, err := store.Generate(context.Background(), claims, AccessToken, 15*time.Minute)
	zhtest.AssertNoError(t, err)

	// Validate and check audience wasn't added
	validatedClaims, err := store.Validate(context.Background(), token)
	zhtest.AssertNoError(t, err)

	hsClaims := validatedClaims.(HS256Claims)
	_, ok := hsClaims["aud"]
	zhtest.AssertFalse(t, ok)
}

func TestGetHS256Subject_Missing(t *testing.T) {
	claims := HS256Claims{
		// No "sub" claim
	}

	sub := GetHS256Subject(claims)
	zhtest.AssertEqual(t, "", sub)
}

func TestGetHS256Expiration_Missing(t *testing.T) {
	claims := HS256Claims{
		// No "exp" claim
	}

	exp := GetHS256Expiration(claims)
	zhtest.AssertTrue(t, exp.IsZero())
}

func TestHS256Store_Close(t *testing.T) {
	secret := []byte("my-secret-key-that-is-32-bytes-for-jwt!")
	opts := HS256Config{}
	store := NewHS256Store(secret, opts)

	err := store.Close()
	zhtest.AssertNoError(t, err)
}
