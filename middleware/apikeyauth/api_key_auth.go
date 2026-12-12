package apikeyauth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

var (
	// ErrMissingKey is set when the request does not present an API key.
	ErrMissingKey = errors.New("missing API key")

	// ErrInvalidKey is set when the presented API key is not accepted.
	ErrInvalidKey = errors.New("invalid API key")

	// ErrLookup is set when a dynamic key lookup fails.
	ErrLookup = errors.New("api key lookup failed")
)

type (
	identityContextKey struct{}
	errorContextKey    struct{}
)

// IdentityContextKey holds the validated [Identity] on the request context.
var IdentityContextKey = identityContextKey{}

// ErrorContextKey holds the authentication error on the request context.
var ErrorContextKey = errorContextKey{}

// GetIdentity retrieves the authenticated API key identity from the request.
func GetIdentity(r *http.Request) (Identity, bool) {
	identity, ok := r.Context().Value(IdentityContextKey).(Identity)
	return identity, ok
}

// GetError retrieves the authentication error from the request.
func GetError(r *http.Request) error {
	err, _ := r.Context().Value(ErrorContextKey).(error)
	return err
}

type compiledKey struct {
	hash     [sha256.Size]byte
	identity Identity
}

// New creates an API key authentication middleware with the provided
// configuration.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("apikeyauth.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "apikeyauth")

	if (len(c.Keys) == 0) == (c.Lookup == nil) {
		panic("apikeyauth: exactly one of Keys or Lookup must be set")
	}

	headerName := c.HeaderName
	if headerName == "" {
		headerName = httpx.HeaderXAPIKey
	}

	var (
		keys      []compiledKey
		lookupKey []byte
	)
	if c.Lookup == nil {
		lookupKey = newLookupKey()
		keys = compileKeys(c.Keys, lookupKey)
	}

	errorHandler := c.ErrorHandler
	if errorHandler == nil {
		errorHandler = defaultErrorHandler
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			presented := ""
			if c.Extractor != nil {
				presented = c.Extractor(r)
			} else {
				presented = extractKey(r, headerName, c.QueryParam)
			}
			if presented == "" {
				reg.Counter("api_key_auth_requests_total", "result").WithLabelValues("missing").Inc()
				reject(w, r, errorHandler, ErrMissingKey)
				return
			}

			var (
				identity Identity
				ok       bool
			)
			if c.Lookup != nil {
				var err error
				identity, ok, err = c.Lookup(r.Context(), presented)
				if err != nil {
					reg.Counter("api_key_auth_requests_total", "result").WithLabelValues("error").Inc()
					reject(w, r, errorHandler, fmt.Errorf("%w: %w", ErrLookup, err))
					return
				}
			} else {
				identity, ok = matchKey(keys, lookupKey, presented)
			}
			if !ok {
				reg.Counter("api_key_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				reject(w, r, errorHandler, ErrInvalidKey)
				return
			}

			// Clone the scopes so a handler or OnSuccess callback cannot mutate
			// the identity shared by every request that uses this key. Empty
			// scopes clone to nil or an empty slice without allocating.
			identity.Scopes = slices.Clone(identity.Scopes)
			reg.Counter("api_key_auth_requests_total", "result").WithLabelValues("valid").Inc()

			ctx := context.WithValue(r.Context(), IdentityContextKey, identity)
			r = r.WithContext(ctx)
			if c.OnSuccess != nil {
				c.OnSuccess(r, identity)
			}
			next.ServeHTTP(w, r)
		})
	}
}

// newLookupKey returns a random key for hashing configured secrets. A keyed
// hash keeps the in-memory digests from being useful without the middleware's
// process-local key.
func newLookupKey() []byte {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic("apikeyauth: failed to generate lookup key: " + err.Error())
	}
	return key
}

// hashSecret returns the keyed digest used for lookup and duplicate detection.
func hashSecret(lookupKey []byte, secret string) [sha256.Size]byte {
	mac := hmac.New(sha256.New, lookupKey)
	_, _ = mac.Write([]byte(secret))
	var out [sha256.Size]byte
	copy(out[:], mac.Sum(nil))
	return out
}

func compileKeys(keys []Key, lookupKey []byte) []compiledKey {
	if len(keys) == 0 {
		panic("apikeyauth: at least one key is required")
	}

	scopesByID := make(map[string][]string, len(keys))
	idsBySecret := make(map[[sha256.Size]byte]string, len(keys))
	compiled := make([]compiledKey, 0, len(keys))

	for _, key := range keys {
		if key.ID == "" {
			panic("apikeyauth: key ID must not be empty")
		}
		if key.Secret == "" {
			panic("apikeyauth: key secret must not be empty")
		}

		if scopes, ok := scopesByID[key.ID]; ok {
			if !sameScopes(scopes, key.Scopes) {
				panic(fmt.Sprintf("apikeyauth: key %q is configured with different scopes", key.ID))
			}
		} else {
			scopesByID[key.ID] = slices.Clone(key.Scopes)
		}

		hash := hashSecret(lookupKey, key.Secret)
		if id, ok := idsBySecret[hash]; ok && id != key.ID {
			panic(fmt.Sprintf("apikeyauth: the same secret is assigned to key IDs %q and %q", id, key.ID))
		}
		idsBySecret[hash] = key.ID

		compiled = append(compiled, compiledKey{
			hash: hash,
			identity: Identity{
				KeyID:  key.ID,
				Scopes: slices.Clone(key.Scopes),
			},
		})
	}

	return compiled
}

// matchKey compares the presented key against every configured key in constant
// time. It deliberately does not stop at the first match, so the number of
// comparisons does not reveal which key matched.
func matchKey(keys []compiledKey, lookupKey []byte, presented string) (Identity, bool) {
	presentedHash := hashSecret(lookupKey, presented)

	var (
		match    int
		identity Identity
	)
	for _, key := range keys {
		equal := subtle.ConstantTimeCompare(presentedHash[:], key.hash[:])
		if equal == 1 {
			identity = key.identity
		}
		match |= equal
	}
	return identity, match == 1
}

func sameScopes(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	a = slices.Clone(a)
	b = slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func extractKey(r *http.Request, headerName, queryParam string) string {
	if value := r.Header.Get(headerName); value != "" {
		return value
	}
	if queryParam != "" {
		return r.URL.Query().Get(queryParam)
	}
	return ""
}

func reject(w http.ResponseWriter, r *http.Request, errorHandler http.HandlerFunc, err error) {
	ctx := context.WithValue(r.Context(), ErrorContextKey, err)
	errorHandler(w, r.WithContext(ctx))
}

func defaultErrorHandler(w http.ResponseWriter, r *http.Request) {
	if errors.Is(GetError(r), ErrLookup) {
		_ = problem.NewDetail(http.StatusInternalServerError, "Authentication unavailable").RenderAuto(w, r)
		return
	}
	_ = problem.NewDetail(http.StatusUnauthorized, "Authentication required").RenderAuto(w, r)
}
