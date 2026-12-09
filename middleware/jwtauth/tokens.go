package jwtauth

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"reflect"
	"time"
)

// GenerateAccessToken generates a new access token for the given claims.
// Automatically sets 'exp' claim based on AccessTokenTTL. If the claims do not
// already contain a 'jti', a new one is added so the token can be revoked.
// Claims may be map[string]any, HS256Claims, or another string-keyed map whose
// values can hold any (for example jwt.MapClaims).
// Requires Store to be configured.
func GenerateAccessToken(r *http.Request, claims JWTClaims, cfg Config) (string, error) {
	if cfg.Store == nil {
		return "", errTokenGeneratorNotConfigured
	}

	ttl := cfg.AccessTokenTTL
	if ttl == 0 {
		ttl = DefaultConfig.AccessTokenTTL
	}

	claims, err := addJTI(claims)
	if err != nil {
		return "", err
	}
	claims = addExpirationToClaims(claims, ttl)

	return cfg.Store.Generate(r.Context(), claims, AccessToken, ttl)
}

// GenerateRefreshToken generates a new refresh token for the given claims.
// Automatically sets 'exp' claim based on RefreshTokenTTL and 'type': 'refresh'.
// If the claims do not already contain a 'jti', a new one is added so the token
// can be revoked. Claims may be map[string]any, HS256Claims, or another
// string-keyed map whose values can hold any (for example jwt.MapClaims).
// Requires Store to be configured.
func GenerateRefreshToken(r *http.Request, claims JWTClaims, cfg Config) (string, error) {
	if cfg.Store == nil {
		return "", errTokenGeneratorNotConfigured
	}

	ttl := cfg.RefreshTokenTTL
	if ttl == 0 {
		ttl = DefaultConfig.RefreshTokenTTL
	}

	claims, err := addJTI(claims)
	if err != nil {
		return "", err
	}
	claims = addExpirationToClaims(claims, ttl)
	claims = addTypeToClaims(claims, TokenTypeRefresh)

	return cfg.Store.Generate(r.Context(), claims, RefreshToken, ttl)
}

// addClaim returns a copy of claims with key set to value, preserving the
// claims' map type. It supports map[string]any, HS256Claims, and other
// string-keyed map types such as jwt.MapClaims. Claims that are not
// string-keyed maps, or whose values cannot hold value, are returned
// unchanged.
func addClaim(claims JWTClaims, key string, value any) JWTClaims {
	switch c := claims.(type) {
	case map[string]any:
		newClaims := deepCopyMap(c)
		if newClaims == nil {
			newClaims = make(map[string]any)
		}
		newClaims[key] = value
		return newClaims
	case HS256Claims:
		newClaims := deepCopyMap(c)
		if newClaims == nil {
			newClaims = make(map[string]any)
		}
		newClaims[key] = value
		return HS256Claims(newClaims)
	default:
		v := reflect.ValueOf(claims)
		if !v.IsValid() || v.Kind() != reflect.Map || v.Type().Key().Kind() != reflect.String {
			return claims
		}

		// The map key kind is string, so converting the string key to a named
		// string type is always valid.
		keyValue := reflect.ValueOf(key).Convert(v.Type().Key())

		valueValue := reflect.ValueOf(value)
		if !valueValue.IsValid() || !valueValue.Type().AssignableTo(v.Type().Elem()) {
			return claims
		}

		// Copy the map so callers' claims are not modified.
		copied := reflect.MakeMapWithSize(v.Type(), v.Len()+1)
		iter := v.MapRange()
		for iter.Next() {
			copied.SetMapIndex(iter.Key(), iter.Value())
		}
		copied.SetMapIndex(keyValue, valueValue)
		return copied.Interface()
	}
}

// addExpirationToClaims adds exp claim to map claims
func addExpirationToClaims(claims JWTClaims, ttl time.Duration) JWTClaims {
	return addClaim(claims, JWTClaimExpiration, time.Now().Add(ttl).Unix())
}

// addTypeToClaims adds type claim to map claims
func addTypeToClaims(claims JWTClaims, tokenType string) JWTClaims {
	return addClaim(claims, JWTClaimType, tokenType)
}

// randRead is a test seam for simulating entropy failures.
var randRead = rand.Read

// generateJTI returns a new random token identifier.
func generateJTI() (string, error) {
	var b [16]byte
	if _, err := randRead(b[:]); err != nil {
		return "", fmt.Errorf("generate jti: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// addJTI adds a random jti claim if the claims don't already have one.
// Any string-keyed map with values that can hold a string is supported,
// including named types such as jwt.MapClaims.
func addJTI(claims JWTClaims) (JWTClaims, error) {
	if getStringClaim(claims, JWTClaimJWTID) != "" {
		return claims, nil
	}
	jti, err := generateJTI()
	if err != nil {
		return nil, err
	}
	return addClaim(claims, JWTClaimJWTID, jti), nil
}
