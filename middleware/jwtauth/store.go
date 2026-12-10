package jwtauth

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// ErrTokenNotConsumable is returned when Consume cannot identify or expire the
// token, so single-use revocation cannot be enforced.
var ErrTokenNotConsumable = errors.New("jwtauth: token cannot be consumed")

// expirationFromClaims reads the exp claim as a time.Time. It accepts the
// numeric types produced by common JWT libraries.
func expirationFromClaims(claims map[string]any) time.Time {
	switch exp := claims[JWTClaimExpiration].(type) {
	case float64:
		return time.Unix(int64(exp), 0)
	case int64:
		return time.Unix(exp, 0)
	case int:
		return time.Unix(int64(exp), 0)
	case json.Number:
		if i, err := exp.Int64(); err == nil {
			return time.Unix(i, 0)
		}
		if f, err := exp.Float64(); err == nil {
			return time.Unix(int64(f), 0)
		}
	case time.Time:
		return exp
	}
	return time.Time{}
}

// RevocationStore defines the interface for JWT token revocation storage by
// token identifier. It is a lower-level interface used by StorageAdapter;
// Revoker is the claims-based interface consumed by the middleware and
// handlers.
type RevocationStore interface {
	// Revoke invalidates a token by its JTI (JWT ID).
	// The TTL should be set to the remaining token lifetime.
	// Returns an error if the revocation operation fails.
	Revoke(ctx context.Context, jti string, ttl time.Duration) error

	// IsRevoked checks if a token has been revoked by its JTI.
	// Returns (true, nil) if revoked, (false, nil) if not revoked.
	// Returns error if the check fails.
	IsRevoked(ctx context.Context, jti string) (bool, error)

	// Close releases resources associated with the store.
	// Returns an error if the close operation fails.
	Close() error
}

// ConsumingRevocationStore is an optional extension to RevocationStore for
// backends that can atomically check and revoke a token identifier.
type ConsumingRevocationStore interface {
	RevocationStore

	// Consume atomically revokes jti and reports whether this caller performed
	// the revocation. It returns false when jti was already revoked.
	Consume(ctx context.Context, jti string, ttl time.Duration) (bool, error)
}

// GetJTI extracts the JWT ID (jti) claim from the claims map.
// Returns empty string if jti is not present or not a string.
func GetJTI(claims map[string]any) string {
	if claims == nil {
		return ""
	}
	if jti, ok := claims[JWTClaimJWTID].(string); ok {
		return jti
	}
	return ""
}
