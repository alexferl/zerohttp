package jwtauth

import (
	"context"
	"errors"
	"time"
)

// slicesEqual compares two string slices for equality
func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i, v := range a {
		if v != b[i] {
			return false
		}
	}
	return true
}

// mockTokenStore is a test implementation of Store
type mockTokenStore struct {
	validateFunc  func(ctx context.Context, token string) (JWTClaims, error)
	generateFunc  func(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error)
	revokeFunc    func(ctx context.Context, claims map[string]any) error
	isRevoked     bool
	isRevokedFunc func(ctx context.Context, claims map[string]any) (bool, error)

	// skipExpirationInjection preserves mock claims without exp, so tests can
	// exercise the middleware's expiration requirement.
	skipExpirationInjection bool
}

func (m *mockTokenStore) Validate(ctx context.Context, token string) (JWTClaims, error) {
	if m.validateFunc != nil {
		claims, err := m.validateFunc(ctx, token)
		if err != nil || m.skipExpirationInjection {
			return claims, err
		}
		// Most tests use claims without exp for brevity. Keep those tests
		// focused on their subject by returning valid claims by default.
		claimsMap, ok := claimsToMap(claims)
		if !ok {
			return claims, nil
		}
		if expirationFromClaims(claimsMap).IsZero() {
			return addExpirationToClaims(claims, time.Hour), nil
		}
		return claims, nil
	}
	return nil, errors.New("validator not configured")
}

func (m *mockTokenStore) Generate(ctx context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
	if m.generateFunc != nil {
		return m.generateFunc(ctx, claims, tokenType, ttl)
	}
	return "", errors.New("generator not configured")
}

func (m *mockTokenStore) Revoke(ctx context.Context, claims map[string]any) error {
	if m.revokeFunc != nil {
		return m.revokeFunc(ctx, claims)
	}
	return nil
}

func (m *mockTokenStore) IsRevoked(ctx context.Context, claims map[string]any) (bool, error) {
	if m.isRevokedFunc != nil {
		return m.isRevokedFunc(ctx, claims)
	}
	return m.isRevoked, nil
}

func (m *mockTokenStore) Close() error {
	return nil
}

// mockConsumingTokenStore adds the optional atomic Consume capability. The
// embedded mock keeps the non-consuming tests on the fallback path.
type mockConsumingTokenStore struct {
	*mockTokenStore
	consumeFunc func(ctx context.Context, claims map[string]any) (bool, error)
}

func (m *mockConsumingTokenStore) Consume(ctx context.Context, claims map[string]any) (bool, error) {
	if m.consumeFunc != nil {
		return m.consumeFunc(ctx, claims)
	}
	return false, errors.New("consume not configured")
}

var (
	_ Store          = (*mockTokenStore)(nil)
	_ ConsumingStore = (*mockConsumingTokenStore)(nil)
)
