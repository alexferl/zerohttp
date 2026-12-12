package apikeyauth

import (
	"context"
	"net/http"
	"slices"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// Key is an accepted API key. Multiple Key values with the same ID are rotation
// aliases and must share the same scopes.
type Key struct {
	// ID identifies the principal associated with the key. It is exposed
	// through [Identity] and must not contain the secret.
	ID string

	// Secret is the value a client presents. Use a high-entropy random value.
	// A secret must not be shared by different IDs.
	Secret string

	// Scopes are application-defined permissions for the identity.
	Scopes []string
}

// Identity is the authenticated principal associated with an API key. Secrets
// are never included.
type Identity struct {
	KeyID  string
	Scopes []string
}

// Config configures API key authentication middleware.
type Config struct {
	// Keys is the static set of accepted API keys. Exactly one of Keys or
	// Lookup must be set. Secrets are stored as keyed hashes in memory and
	// compared in constant time against every configured key.
	Keys []Key

	// Lookup resolves a presented key dynamically. Exactly one of Keys or
	// Lookup must be set. Lookup must compare secrets in constant time and must
	// fail closed on errors.
	Lookup func(ctx context.Context, presented string) (Identity, bool, error)

	// Extractor returns the presented key. When set, HeaderName and QueryParam
	// are ignored.
	Extractor func(r *http.Request) string

	// HeaderName is the request header containing the key.
	// Default: "X-API-Key"
	HeaderName string

	// QueryParam, when non-empty, allows the key to be supplied as a query
	// parameter. Query strings leak through logs, proxies, and browser history,
	// so this is disabled by default. The header takes precedence when both are
	// present. Exclude these paths from the cache: the key becomes part of the
	// URL and therefore the cache key.
	// Default: ""
	QueryParam string

	// ErrorHandler is called when authentication fails. The failure is
	// available through [GetError].
	// Default: 401 for missing or invalid keys, 500 for lookup failures.
	ErrorHandler http.HandlerFunc

	// OnSuccess is called after a key is accepted. The identity is already
	// available through [GetIdentity] on the request passed to the callback.
	OnSuccess func(r *http.Request, identity Identity)

	// ExcludedPaths contains paths that skip API key authentication.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where API key authentication is explicitly
	// applied. If set, authentication will only occur for paths matching these
	// patterns. Supports exact matches, prefixes (ending with /), and wildcards
	// (ending with *). If empty, authentication applies to all paths (subject
	// to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will
	// panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns the default configuration for the API key middleware.
func DefaultConfig() Config {
	return Config{
		HeaderName:    httpx.HeaderXAPIKey,
		QueryParam:    "",
		ExcludedPaths: []string{},
		IncludedPaths: []string{},
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Keys != nil {
		d.Keys = slices.Clone(c.Keys)
	}
	if c.Lookup != nil {
		d.Lookup = c.Lookup
	}
	if c.Extractor != nil {
		d.Extractor = c.Extractor
	}
	if c.HeaderName != "" {
		d.HeaderName = c.HeaderName
	}
	if c.QueryParam != "" {
		d.QueryParam = c.QueryParam
	}
	if c.ErrorHandler != nil {
		d.ErrorHandler = c.ErrorHandler
	}
	if c.OnSuccess != nil {
		d.OnSuccess = c.OnSuccess
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}
