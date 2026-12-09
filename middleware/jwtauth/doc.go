// Package jwtauth provides JWT authentication middleware.
//
// The middleware provides pluggable JWT authentication. Users bring their own
// JWT library by implementing the Store interface.
//
// # Usage
//
//	import "github.com/alexferl/zerohttp/middleware/jwtauth"
//
//	app.Use(jwtauth.New(jwtauth.Config{
//	    Store: myStore,
//	    RequiredClaims: []string{"sub"},
//	}))
//
// # Built-in HS256
//
// For a zero-dependency option, use the built-in HS256 implementation:
//
//	app.Use(jwtauth.New(jwtauth.Config{
//	    Store: jwtauth.NewHS256Store(secret, opts),
//	}))
//
// # Token Revocation
//
// For token revocation (logout/refresh), implement Revoke and IsRevoked on
// your Store. Stores that can check and revoke atomically should also
// implement ConsumingStore. Use NewStorageAdapter for Revoke and IsRevoked, or
// NewConsumingStorageAdapter with a storage.Locker backend to get atomic
// Consume as well.
//
//	// Share storage between idempotency, cache, and jwtauth
//	redisStorage := storage.NewRedisStorage(redisClient, storage.RedisStorageConfig{})
//	revocationStore := jwtauth.NewStorageAdapter(redisStorage)
//
//	// Use with your custom Store
//	myStore := &myStoreImpl{RevocationStore: revocationStore}
//
// GenerateAccessToken and GenerateRefreshToken add a random jti when the
// claims do not already contain one, so revocation by jti works without extra
// setup. This includes named string-keyed map types such as jwt.MapClaims.
// RefreshTokenHandler revokes the presented token and issues a new pair with a
// fresh shared jti; it can respond with 204 and no body when CookieOnly is
// enabled. LogoutTokenHandler is idempotent for a presented token: an invalid,
// expired, or already revoked token still clears both cookies and returns 204.
// A request without a token returns 204 without changing cookies; mount the
// handler behind CSRF protection when cookies are enabled.
//
// Stores that implement ConsumingStore get atomic refresh-token consumption.
// Consume checks and revokes the token in one operation, so concurrent requests
// cannot both rotate the same refresh token. Use an atomic primitive such as
// Redis SET NX. The built-in HS256Store implements ConsumingStore and keeps
// revocations in memory for the life of the process; use a database-backed
// Store when multiple instances must share revocation state. Refresh tokens
// without exp cannot be consumed and return ErrTokenNotConsumable.
//
// ConsumingStoreAdapter combines a Store used for validation and generation
// with a ConsumingRevocationStore. It derives the jti and TTL from the claims:
//
//	revocations, err := jwtauth.NewConsumingStorageAdapter(redisStorage)
//	if err != nil {
//	    log.Fatal(err)
//	}
//	store := jwtauth.NewConsumingStoreAdapter(validationStore, revocations)
//
// RefreshTokenHandler and LogoutTokenHandler validate that RefreshTokenTTL is
// at least AccessTokenTTL when they are constructed. Logout revokes with the
// refresh token's expiration, so a shorter refresh TTL would leave the access
// token valid after logout. The New middleware does not mint or consume
// refresh tokens and accepts any TTL combination.
//
// Stores without Consume use IsRevoked followed by Revoke. That fallback is not
// safe under concurrent refreshes. A future major version may split the store
// interfaces so refresh-token handling requires an atomic store without forcing
// that capability on stores used only for validation.
//
// Wrappers around a ConsumingStore must forward Consume explicitly. Embedding
// only Store hides the method and silently selects the fallback. The same
// applies to HS256Store: a wrapper that embeds *HS256Store and overrides Revoke
// or IsRevoked must also override Consume, or the promoted in-memory method
// bypasses the wrapper's backend.
//
// Refresh tokens issued by older versions may lack exp or jti. Tokens without
// exp cannot be consumed and the refresh handler returns 422. HS256Store and
// the golang-jwt and lestrrat examples fall back to a sub:exp key for tokens
// with exp but no jti. NewConsumingStoreAdapter and the cookie and refresh
// examples require a jti and also return 422 without one. Keep a
// non-consuming Store or have clients log in again until old refresh tokens
// expire.
//
// # Accessing Claims
//
// Retrieve validated claims in handlers:
//
//	claims := jwtauth.GetClaims(r)
//	sub := claims.Subject()
//
// Security Note: The built-in HS256 uses HMAC-SHA256 symmetric signing.
// For asymmetric keys (RS256, ES256, EdDSA), use golang-jwt/jwt or lestrrat-go/jwx.
package jwtauth
