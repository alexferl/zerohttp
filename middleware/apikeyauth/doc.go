// Package apikeyauth provides API key authentication middleware.
//
// Keys are hashed with SHA-256 in memory and compared in constant time. Every
// configured key is compared on each request, so the comparison time does not
// reveal which key matched.
//
// # Usage
//
//	import "github.com/alexferl/zerohttp/middleware/apikeyauth"
//
//	app.Use(apikeyauth.New(apikeyauth.Config{
//	    Keys: []apikeyauth.Key{
//	        {ID: "service-a", Secret: os.Getenv("API_KEY"), Scopes: []string{"read"}},
//	    },
//	}))
//
// By default the key is read from the X-API-Key header. Set QueryParam to also
// accept a query parameter, or Extractor to use a custom source. Query strings
// leak through logs, proxies, and browser history, so query extraction is
// disabled by default. If QueryParam is enabled, exclude those paths from the
// cache; the key becomes part of the URL and therefore the cache key.
//
// # Rotation
//
// Multiple Key values with the same ID are rotation aliases. Keep the old and
// new secrets configured together while clients migrate, then remove the old
// one:
//
//	Keys: []apikeyauth.Key{
//	    {ID: "service-a", Secret: os.Getenv("API_KEY_NEW"), Scopes: []string{"read"}},
//	    {ID: "service-a", Secret: os.Getenv("API_KEY_OLD"), Scopes: []string{"read"}},
//	}
//
// For dynamic keys or expiry, set Lookup instead of Keys. Lookup must compare
// secrets in constant time and fail closed on errors.
//
// # Identity
//
// The authenticated identity is available from the request context:
//
//	identity, ok := apikeyauth.GetIdentity(r)
//	if !ok || !slices.Contains(identity.Scopes, "read") {
//	    // reject
//	}
//
// Missing and invalid keys return the same 401 response by default, so the
// middleware does not act as a key oracle. Lookup failures return 500. A custom
// ErrorHandler can inspect the failure through GetError.
//
// # Cache
//
// The cache middleware bypasses Authorization and Cookie requests by default.
// When using a custom header such as X-API-Key, configure the cache to bypass
// it too:
//
//	app.Use(cache.New(cache.Config{
//	    BypassRequestHeaders: []string{httpx.HeaderXAPIKey},
//	}))
package apikeyauth
