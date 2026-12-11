package mtls

import (
	"net/http"
	"slices"
	"time"
)

// Config allows customization of mTLS middleware behavior.
type Config struct {
	// CRLFile is the path to a PEM or DER encoded certificate revocation
	// list. The CRL is loaded at startup and reloaded when the file changes.
	// Takes precedence over CRL.
	// Default: ""
	CRLFile string

	// CRL is a PEM or DER encoded certificate revocation list loaded once at
	// startup. Use CRLFile for automatic reloading.
	// Default: nil
	CRL []byte

	// CRLReloadInterval is how often CRLFile is checked for changes.
	// A negative value disables reloading after startup. A zero value uses
	// the default, because zero-valued config fields are not merged.
	// Default: time.Minute
	CRLReloadInterval time.Duration

	// AllowExpiredCRL continues serving requests when the CRL NextUpdate has
	// passed. By default an expired CRL rejects requests.
	// Default: false
	AllowExpiredCRL bool

	// AllowUnverified accepts peer certificates that do not have a verified
	// chain. Enable this only with a TLS ClientAuth policy that does not
	// verify certificates.
	// Default: false
	AllowUnverified bool

	// StatusCode is returned when a request is rejected.
	// Default: 403
	StatusCode int

	// Message is the Problem Details detail returned when no client
	// certificate is present.
	// Default: "client certificate required"
	Message string

	// ExcludedPaths contains paths to skip.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where the middleware is explicitly applied.
	// If set, the middleware only runs for paths matching these patterns.
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// ExcludedFunc is a custom function to determine if the middleware should
	// be skipped for a request.
	ExcludedFunc func(r *http.Request) bool
}

// DefaultConfig returns the default values for mTLS configuration.
func DefaultConfig() Config {
	return Config{
		CRLReloadInterval: time.Minute,
		StatusCode:        http.StatusForbidden,
		Message:           "client certificate required",
		ExcludedPaths:     []string{},
		IncludedPaths:     []string{},
		ExcludedFunc:      nil,
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.CRLFile != "" {
		d.CRLFile = c.CRLFile
	}
	if c.CRL != nil {
		d.CRL = slices.Clone(c.CRL)
	}
	if c.CRLReloadInterval != 0 {
		d.CRLReloadInterval = c.CRLReloadInterval
	}
	if c.AllowExpiredCRL {
		d.AllowExpiredCRL = true
	}
	if c.AllowUnverified {
		d.AllowUnverified = true
	}
	if c.StatusCode != 0 {
		d.StatusCode = c.StatusCode
	}
	if c.Message != "" {
		d.Message = c.Message
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	if c.ExcludedFunc != nil {
		d.ExcludedFunc = c.ExcludedFunc
	}
	return d
}
