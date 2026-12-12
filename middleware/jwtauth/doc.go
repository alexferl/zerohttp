// Package jwtauth provides JWT authentication middleware.
//
// The middleware provides pluggable JWT authentication. Users bring their own
// JWT library by implementing Validator, and optionally Generator and Revoker.
// Store is a convenience interface that provides all three.
//
// Tokens must contain a valid exp claim by default. Set
// Config.AllowMissingExpiration to accept tokens without exp when integrating
// with a store that enforces lifetime elsewhere. The built-in HS256 store
// always requires exp.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/jwtauth"
//
//	app.Use(jwtauth.New(jwtauth.Config{
//	    Validator: myValidator,
//	    Revoker: myRevoker, // optional
//	    RequiredClaims: []string{"sub"},
//	}))
//
// Config.Store remains available when one value implements Validator,
// Generator, and Revoker. Explicit Validator, Generator, and Revoker fields
// take precedence over Store.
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
// For token revocation (logout/refresh), configure a Revoker or implement
// Revoke and IsRevoked on your Store. Use NewStorageAdapter to back them with
// a storage.Storage:
//
//	// Share storage between idempotency, cache, and jwtauth
//	redisStorage := storage.NewRedisStorage(redisClient, storage.RedisStorageConfig{})
//	revocationStore, err := jwtauth.NewStorageAdapter(redisStorage)
//	if err != nil {
//	    log.Fatal(err)
//	}
//	myStore := &myStoreImpl{RevocationStore: revocationStore}
//
// GenerateAccessToken and GenerateRefreshToken add a random jti and exp when
// the claims do not already contain them, so revocation by jti works without
// extra setup. This includes named string-keyed map types such as jwt.MapClaims.
// RefreshTokenHandler preserves the validated refresh token's application
// claims by default, or replaces them through Config.RefreshClaims, then
// revokes the presented token and issues a new pair with a fresh shared jti.
// It can respond with 204 and no body when CookieOnly is enabled.
// LogoutTokenHandler is idempotent for a presented token: an invalid, expired,
// or already revoked token still clears both cookies and returns 204.
// A request without a token returns 204 without changing cookies; mount the
// handler behind CSRF protection when cookies are enabled.
//
// Revokers that can check and revoke atomically should also implement
// ConsumingStore. RefreshTokenHandler then uses Consume for single-use rotation
// instead of the racy IsRevoked/Revoke fallback. HS256Store does this in
// memory; use a shared store for multiple instances. To combine a
// validation/generation Store with a storage.Locker backend:
//
//	revocations, err := jwtauth.NewConsumingStorageAdapter(redisStorage)
//	if err != nil {
//	    log.Fatal(err)
//	}
//	store := jwtauth.NewConsumingStoreAdapter(validationStore, revocations)
//
// RefreshTokenHandler and LogoutTokenHandler require RefreshTokenTTL to be at
// least AccessTokenTTL. Refresh tokens without exp are rejected. Wrappers
// around a ConsumingStore must forward Consume explicitly; embedding only
// Revoker hides it and selects the fallback.
//
// # Accessing Claims
//
// Retrieve validated claims in handlers:
//
//	claims := jwtauth.GetClaims(r)
//	sub := claims.Subject()
//
// The middleware deep-copies claims before passing them to OnSuccess and the
// request context, so mutating one does not affect the other or the store.
//
// Security Note: The built-in HS256 uses HMAC-SHA256 symmetric signing.
// For asymmetric keys (RS256, ES256, EdDSA), use golang-jwt/jwt or lestrrat-go/jwx.
package jwtauth
