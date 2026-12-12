package jwtauth

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"time"
)

var (
	// errUnsupportedClaims means the claims value cannot hold the standard
	// registered claims required for a revocable, expiring token.
	errUnsupportedClaims = errors.New("jwtauth: claims must be a string-keyed map")
	// errClaimsNotGenerated means a required claim could not be added.
	errClaimsNotGenerated = errors.New("jwtauth: unable to add required claims")
)

// GenerateAccessToken generates a new access token for the given claims.
// Automatically sets 'exp' claim based on AccessTokenTTL. If the claims do not
// already contain a 'jti', a new one is added so the token can be revoked.
// A nil claims value is treated as an empty claims map.
// Claims may be map[string]any, HS256Claims, or another string-keyed map whose
// values can hold any (for example jwt.MapClaims).
// Requires Generator or Store to be configured.
//
// GenerateAccessToken and GenerateRefreshToken each mint their own jti when the
// claims do not already contain one. Use GenerateTokenPair to issue a pair
// whose tokens share a jti, so revoking either token revokes both.
func GenerateAccessToken(r *http.Request, claims JWTClaims, cfg Config) (string, error) {
	generator := cfg.generator()
	if generator == nil {
		return "", errTokenGeneratorNotConfigured
	}

	ttl := cfg.AccessTokenTTL
	if ttl == 0 {
		ttl = DefaultConfig().AccessTokenTTL
	}

	claims, err := prepareClaimsForGeneration(claims)
	if err != nil {
		return "", err
	}
	claims, err = addJTI(claims)
	if err != nil {
		return "", err
	}
	claims = addExpirationToClaims(claims, ttl)
	if err := requireExpirationClaim(claims); err != nil {
		return "", err
	}

	return generator.Generate(r.Context(), claims, AccessToken, ttl)
}

// GenerateRefreshToken generates a new refresh token for the given claims.
// Automatically sets 'exp' claim based on RefreshTokenTTL and 'type': 'refresh'.
// If the claims do not already contain a 'jti', a new one is added so the token
// can be revoked. A nil claims value is treated as an empty claims map.
// Claims may be map[string]any, HS256Claims, or another string-keyed map whose
// values can hold any (for example jwt.MapClaims).
// Requires Generator or Store to be configured.
//
// For a revocable access and refresh pair, use GenerateTokenPair. Calling this
// helper separately from GenerateAccessToken mints a second jti unless the
// caller supplies a shared one in claims.
func GenerateRefreshToken(r *http.Request, claims JWTClaims, cfg Config) (string, error) {
	generator := cfg.generator()
	if generator == nil {
		return "", errTokenGeneratorNotConfigured
	}

	ttl := cfg.RefreshTokenTTL
	if ttl == 0 {
		ttl = DefaultConfig().RefreshTokenTTL
	}

	claims, err := prepareClaimsForGeneration(claims)
	if err != nil {
		return "", err
	}
	claims, err = addJTI(claims)
	if err != nil {
		return "", err
	}
	claims = addExpirationToClaims(claims, ttl)
	claims = addTypeToClaims(claims, TokenTypeRefresh)
	if err := requireExpirationClaim(claims); err != nil {
		return "", err
	}
	if getStringClaim(claims, JWTClaimType) != TokenTypeRefresh {
		return "", errClaimsNotGenerated
	}

	return generator.Generate(r.Context(), claims, RefreshToken, ttl)
}

// GenerateTokenPair generates an access token and a refresh token that share a
// jti. Revoking either token therefore revokes the pair, including when the
// refresh token outlives the access token. Claims are prepared once, so the
// pair keeps the same application claims. A nil claims value is treated as an
// empty claims map.
// Requires Generator or Store to be configured.
func GenerateTokenPair(r *http.Request, claims JWTClaims, cfg Config) (string, string, error) {
	generator := cfg.generator()
	if generator == nil {
		return "", "", errTokenGeneratorNotConfigured
	}

	accessTTL := cfg.AccessTokenTTL
	if accessTTL == 0 {
		accessTTL = DefaultConfig().AccessTokenTTL
	}
	refreshTTL := cfg.RefreshTokenTTL
	if refreshTTL == 0 {
		refreshTTL = DefaultConfig().RefreshTokenTTL
	}

	prepared, err := prepareClaimsForGeneration(claims)
	if err != nil {
		return "", "", err
	}
	prepared, err = addJTI(prepared)
	if err != nil {
		return "", "", err
	}

	accessClaims := addExpirationToClaims(prepared, accessTTL)
	if err := requireExpirationClaim(accessClaims); err != nil {
		return "", "", err
	}
	accessToken, err := generator.Generate(r.Context(), accessClaims, AccessToken, accessTTL)
	if err != nil {
		return "", "", err
	}

	refreshClaims := addExpirationToClaims(prepared, refreshTTL)
	refreshClaims = addTypeToClaims(refreshClaims, TokenTypeRefresh)
	if err := requireExpirationClaim(refreshClaims); err != nil {
		return "", "", err
	}
	if getStringClaim(refreshClaims, JWTClaimType) != TokenTypeRefresh {
		return "", "", errClaimsNotGenerated
	}
	refreshToken, err := generator.Generate(r.Context(), refreshClaims, RefreshToken, refreshTTL)
	if err != nil {
		return "", "", err
	}

	return accessToken, refreshToken, nil
}

// prepareClaimsForGeneration copies string-keyed claims and treats nil claims
// as an empty map. Unsupported claim types return an error instead of silently
// producing a token without the registered claims required for revocation.
func prepareClaimsForGeneration(claims JWTClaims) (JWTClaims, error) {
	if claims == nil {
		return map[string]any{}, nil
	}
	switch c := claims.(type) {
	case map[string]any:
		if c == nil {
			return map[string]any{}, nil
		}
		return deepCopyMap(c), nil
	case HS256Claims:
		if c == nil {
			return HS256Claims{}, nil
		}
		return HS256Claims(deepCopyMap(c)), nil
	default:
		if _, ok := claimsToMap(c); !ok {
			return nil, errUnsupportedClaims
		}
		return c, nil
	}
}

// requireExpirationClaim verifies that exp was added and is a supported value.
func requireExpirationClaim(claims JWTClaims) error {
	m, ok := claimsToMap(claims)
	if !ok {
		return errUnsupportedClaims
	}
	if expirationFromClaims(m).IsZero() {
		return errClaimsNotGenerated
	}
	return nil
}

// addClaim returns a copy of claims with key set to value, preserving the
// claims' map type. It supports map[string]any, HS256Claims, and other
// string-keyed map types such as jwt.MapClaims. Nil claims are treated as an
// empty map. Claims that are not string-keyed maps, or whose values cannot
// hold value, are returned unchanged.
func addClaim(claims JWTClaims, key string, value any) JWTClaims {
	if claims == nil {
		return map[string]any{key: value}
	}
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
		if !v.IsValid() || v.Kind() != reflect.Map || v.IsNil() || v.Type().Key().Kind() != reflect.String {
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
	updated := addClaim(claims, JWTClaimJWTID, jti)
	if getStringClaim(updated, JWTClaimJWTID) == "" {
		return nil, errUnsupportedClaims
	}
	return updated, nil
}
