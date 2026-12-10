package jwtauth

import (
	"container/heap"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// hs256RevocationEntry is a min-heap entry ordered by expiration. An entry can
// become stale when a jti's expiration is extended; pruneLocked compares it
// with the map before deleting the jti.
type hs256RevocationEntry struct {
	key string
	exp time.Time
}

type hs256RevocationHeap []hs256RevocationEntry

func (h hs256RevocationHeap) Len() int           { return len(h) }
func (h hs256RevocationHeap) Less(i, j int) bool { return h[i].exp.Before(h[j].exp) }
func (h hs256RevocationHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *hs256RevocationHeap) Push(x any)        { *h = append(*h, x.(hs256RevocationEntry)) }
func (h *hs256RevocationHeap) Pop() any {
	old := *h
	n := len(old)
	entry := old[n-1]
	old[n-1] = hs256RevocationEntry{}
	*h = old[:n-1]
	if n == 1 {
		*h = nil
	}
	return entry
}

// HS256Store implements Validator, Generator, Revoker, and ConsumingStore
// using HMAC-SHA256.
// This provides a zero-dependency JWT implementation using only the standard library.
//
// Revocations are kept in memory for the life of the process. Use a
// database-backed Store when multiple instances must share revocation state.
// The map retains one entry per consumed or revoked token until its expiration,
// so memory grows with refresh rate multiplied by refresh token TTL.
//
// Legacy tokens without a jti fall back to a sub and exp key. Access and
// refresh tokens from the same legacy pair do not share a revocation marker
// because their expirations differ. Tokens without exp are rejected.
//
// Wrappers that embed *HS256Store and override Revoke or IsRevoked must also
// override Consume. Otherwise Go promotes the in-memory Consume and bypasses
// the wrapper's revocation backend.
type HS256Store struct {
	secret []byte
	opts   HS256Config

	mu          sync.RWMutex
	revoked     map[string]time.Time // revocation key -> expiration
	expirations hs256RevocationHeap
}

var (
	_ Store          = (*HS256Store)(nil)
	_ ConsumingStore = (*HS256Store)(nil)
)

// NewHS256Store creates a new HS256Store.
// This provides a zero-dependency JWT implementation that satisfies Validator,
// Generator, Revoker, and ConsumingStore.
//
// Example:
//
//	store := jwtauth.NewHS256Store([]byte("your-secret"), jwtauth.HS256Config{
//	    Issuer: "my-app",
//	})
//
//	cfg := Config{
//	    Store: store,
//	}
func NewHS256Store(secret []byte, opts HS256Config) *HS256Store {
	validateHS256Secret(secret)
	return &HS256Store{
		secret:  secret,
		opts:    opts,
		revoked: make(map[string]time.Time),
	}
}

func validateHS256Secret(secret []byte) {
	if len(secret) < 32 {
		panic(fmt.Sprintf("HS256 secret must be at least 32 bytes, got %d bytes. Use a cryptographically secure random key.", len(secret)))
	}
}

// Validate parses and validates an HS256 JWT token.
func (s *HS256Store) Validate(_ context.Context, token string) (JWTClaims, error) {
	return parseHS256Token(token, s.secret, s.opts)
}

// Generate creates a new HS256 JWT token for the given claims.
// It adds the exp claim from ttl and marks refresh tokens with type=refresh.
// Claims must contain exp, either supplied by the caller or added from a
// positive ttl. Tokens without exp are rejected.
func (s *HS256Store) Generate(_ context.Context, claims JWTClaims, tokenType TokenType, ttl time.Duration) (string, error) {
	if ttl > 0 {
		claims = addExpirationToClaims(claims, ttl)
	}
	if tokenType == RefreshToken {
		claims = addTypeToClaims(claims, TokenTypeRefresh)
	}
	return generateHS256Token(claims, s.secret, s.opts)
}

// Revoke invalidates a token by its revocation key until its exp.
// If the key is already revoked with a later expiration, the later expiration
// is kept. Revocations are stored in memory for the life of the process.
//
// Access and refresh tokens normally share a jti but have different
// expirations. Revoke callers should pass the longest-lived token's claims.
func (s *HS256Store) Revoke(_ context.Context, claims map[string]any) error {
	key := hs256RevocationKey(claims)
	exp := expirationFromClaims(claims)
	if key == "" || exp.IsZero() {
		return nil
	}

	now := time.Now()
	if !now.Before(exp) {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.revokeLocked(key, exp, now)
	return nil
}

func (s *HS256Store) revokeLocked(key string, exp, now time.Time) {
	if s.revoked == nil {
		s.revoked = make(map[string]time.Time)
	}
	if existing, found := s.revoked[key]; found && now.Before(existing) && !existing.Before(exp) {
		return
	}
	s.revoked[key] = exp
	heap.Push(&s.expirations, hs256RevocationEntry{key: key, exp: exp})
	s.pruneLocked(now)
}

// IsRevoked reports whether the token was revoked and has not expired.
func (s *HS256Store) IsRevoked(_ context.Context, claims map[string]any) (bool, error) {
	key := hs256RevocationKey(claims)
	if key == "" {
		return false, nil
	}

	now := time.Now()
	s.mu.RLock()
	defer s.mu.RUnlock()

	exp, found := s.revoked[key]
	return found && now.Before(exp), nil
}

// Consume atomically revokes the token and reports whether this caller won.
// Tokens without an exp or a stable identifier cannot be consumed and return
// ErrTokenNotConsumable. Tokens without a jti use a sub:exp fallback.
func (s *HS256Store) Consume(_ context.Context, claims map[string]any) (bool, error) {
	key := hs256RevocationKey(claims)
	exp := expirationFromClaims(claims)
	if exp.IsZero() || key == "" {
		return false, ErrTokenNotConsumable
	}

	now := time.Now()
	if !now.Before(exp) {
		return false, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.revoked == nil {
		s.revoked = make(map[string]time.Time)
	}
	if existing, found := s.revoked[key]; found && now.Before(existing) {
		if exp.After(existing) {
			s.revoked[key] = exp
			heap.Push(&s.expirations, hs256RevocationEntry{key: key, exp: exp})
		}
		return false, nil
	}
	s.revoked[key] = exp
	heap.Push(&s.expirations, hs256RevocationEntry{key: key, exp: exp})
	s.pruneLocked(now)
	return true, nil
}

// pruneLocked drops expired heap entries. The map is only reduced when the
// heap entry still matches the current expiration, so stale entries from
// extended revocations are skipped without scanning the map.
func (s *HS256Store) pruneLocked(now time.Time) {
	for len(s.expirations) > 0 && !now.Before(s.expirations[0].exp) {
		entry := heap.Pop(&s.expirations).(hs256RevocationEntry)
		if exp, found := s.revoked[entry.key]; found && exp.Equal(entry.exp) {
			delete(s.revoked, entry.key)
		}
	}
}

// hs256RevocationKey returns a stable revocation key. GenerateAccessToken and
// GenerateRefreshToken add a jti when the caller does not provide one; the pair
// shares a marker only when the caller supplies the same jti to both. Legacy
// tokens without a jti fall back to sub and exp.
func hs256RevocationKey(claims map[string]any) string {
	if jti := GetJTI(claims); jti != "" {
		return "jti:" + jti
	}
	sub, _ := claims[JWTClaimSubject].(string)
	exp := expirationFromClaims(claims)
	if sub != "" && !exp.IsZero() {
		return fmt.Sprintf("sub:%s:%d", sub, exp.Unix())
	}
	return ""
}

// Close releases resources associated with the store.
// For HS256Store, this is a no-op.
func (s *HS256Store) Close() error {
	return nil
}

// HS256Config configures the built-in HS256 JWT implementation.
//
// Security Note: This implementation uses HMAC-SHA256 symmetric signing. It is suitable
// for simple use cases and when you control both token issuance and validation. For
// production systems requiring asymmetric keys (RS256, ES256, EdDSA), key rotation,
// or JWKS support, use a proper JWT library like golang-jwt/jwt or lestrrat-go/jwx.
//
// The secret passed to NewHS256Store, HS256Validator, or HS256Generator must be
// kept secure. Use a cryptographically secure random key with at least 256 bits
// (32 bytes) of entropy. Do not hardcode secrets in source code.
type HS256Config struct {
	// Secret is ignored; pass the secret to NewHS256Store, HS256Validator, or
	// HS256Generator instead.
	//
	// Deprecated: this field was never read by the package and remains only
	// for source compatibility.
	Secret []byte

	// Issuer is the JWT issuer (iss claim)
	Issuer string

	// Audience is the JWT audience (aud claim)
	Audience string

	// ValidateIssuer validates the issuer claim
	ValidateIssuer bool

	// ValidateAudience validates the audience claim
	ValidateAudience bool
}

// HS256Claims represents JWT claims for the built-in HS256 implementation
type HS256Claims map[string]any

// HS256Validator creates a TokenValidator function for HS256 tokens
// This provides a zero-dependency JWT implementation using only the standard library
func HS256Validator(secret []byte, opts HS256Config) func(token string) (JWTClaims, error) {
	validateHS256Secret(secret)
	return func(token string) (JWTClaims, error) {
		return parseHS256Token(token, secret, opts)
	}
}

// HS256Generator creates a TokenGenerator function for HS256 tokens.
// The claims must include exp; tokens without exp are rejected.
func HS256Generator(secret []byte, opts HS256Config) func(claims JWTClaims, tokenType TokenType) (string, error) {
	validateHS256Secret(secret)
	return func(claims JWTClaims, tokenType TokenType) (string, error) {
		return generateHS256Token(claims, secret, opts)
	}
}

// GetHS256Subject extracts the subject from HS256 claims
func GetHS256Subject(claims JWTClaims) string {
	hsClaims, ok := claims.(HS256Claims)
	if !ok {
		return ""
	}

	if sub, ok := hsClaims["sub"].(string); ok {
		return sub
	}
	return ""
}

// GetHS256Expiration extracts the expiration time from HS256 claims
func GetHS256Expiration(claims JWTClaims) time.Time {
	hsClaims, ok := claims.(HS256Claims)
	if !ok {
		return time.Time{}
	}
	return expirationFromClaims(map[string]any(hsClaims))
}

// parseHS256Token parses and validates an HS256 JWT token
func parseHS256Token(tokenString string, secret []byte, opts HS256Config) (JWTClaims, error) {
	parts := strings.Split(tokenString, ".")
	if len(parts) != 3 {
		return nil, errors.New("invalid token format")
	}

	headerB64, payloadB64, signatureB64 := parts[0], parts[1], parts[2]

	headerJSON, err := base64.RawURLEncoding.DecodeString(headerB64)
	if err != nil {
		return nil, fmt.Errorf("invalid header: %w", err)
	}

	var header struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return nil, fmt.Errorf("invalid header JSON: %w", err)
	}

	if header.Alg != "HS256" {
		return nil, fmt.Errorf("unsupported algorithm: %s", header.Alg)
	}

	payloadJSON, err := base64.RawURLEncoding.DecodeString(payloadB64)
	if err != nil {
		return nil, fmt.Errorf("invalid payload: %w", err)
	}

	var claims HS256Claims
	if err := json.Unmarshal(payloadJSON, &claims); err != nil {
		return nil, fmt.Errorf("invalid payload JSON: %w", err)
	}

	providedSignature, err := base64.RawURLEncoding.DecodeString(signatureB64)
	if err != nil {
		return nil, errors.New("invalid signature encoding")
	}
	expectedSignature := signHS256Bytes(headerB64+"."+payloadB64, secret)
	if !hmac.Equal(providedSignature, expectedSignature) {
		return nil, errors.New("invalid signature")
	}

	if raw, ok := claims["exp"]; ok {
		exp, ok := raw.(float64)
		if !ok {
			return nil, errors.New("invalid exp claim")
		}
		if time.Now().Unix() >= int64(exp) {
			return nil, errors.New("token expired")
		}
	} else {
		return nil, errors.New("missing exp claim")
	}

	if raw, ok := claims["nbf"]; ok {
		nbf, ok := raw.(float64)
		if !ok {
			return nil, errors.New("invalid nbf claim")
		}
		if time.Now().Unix() < int64(nbf) {
			return nil, errors.New("token not yet valid")
		}
	}

	if opts.ValidateIssuer && opts.Issuer != "" {
		if iss, ok := claims["iss"].(string); !ok || iss != opts.Issuer {
			return nil, errors.New("invalid issuer")
		}
	}

	if opts.ValidateAudience && opts.Audience != "" {
		aud, ok := claims["aud"]
		if !ok {
			return nil, errors.New("missing audience")
		}

		switch v := aud.(type) {
		case string:
			if v != opts.Audience {
				return nil, errors.New("invalid audience")
			}
		case []any:
			found := false
			for _, a := range v {
				if s, ok := a.(string); ok && s == opts.Audience {
					found = true
					break
				}
			}
			if !found {
				return nil, errors.New("invalid audience")
			}
		default:
			return nil, errors.New("invalid audience format")
		}
	}

	return claims, nil
}

// generateHS256Token generates an HS256 JWT token
func generateHS256Token(claims JWTClaims, secret []byte, opts HS256Config) (string, error) {
	claimsMap, ok := claimsToMap(claims)
	if !ok {
		return "", errors.New("unsupported claims type for HS256")
	}
	hsClaims := HS256Claims(deepCopyMap(claimsMap))

	if opts.Issuer != "" {
		hsClaims["iss"] = opts.Issuer
	}

	if opts.Audience != "" {
		hsClaims["aud"] = opts.Audience
	}

	if _, ok := hsClaims["iat"]; !ok {
		hsClaims["iat"] = time.Now().Unix()
	}

	if expirationFromClaims(map[string]any(hsClaims)).IsZero() {
		return "", errors.New("missing exp claim")
	}

	header := map[string]string{
		"alg": "HS256",
		"typ": "JWT",
	}

	headerJSON, err := json.Marshal(header)
	if err != nil {
		return "", fmt.Errorf("failed to marshal header: %w", err)
	}

	payloadJSON, err := json.Marshal(hsClaims)
	if err != nil {
		return "", fmt.Errorf("failed to marshal payload: %w", err)
	}

	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	payloadB64 := base64.RawURLEncoding.EncodeToString(payloadJSON)

	signature := signHS256(headerB64+"."+payloadB64, secret)

	return headerB64 + "." + payloadB64 + "." + signature, nil
}

// signHS256 creates a base64-encoded HMAC-SHA256 signature.
func signHS256(data string, secret []byte) string {
	return base64.RawURLEncoding.EncodeToString(signHS256Bytes(data, secret))
}

// signHS256Bytes creates the raw HMAC-SHA256 signature.
func signHS256Bytes(data string, secret []byte) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(data))
	return h.Sum(nil)
}
