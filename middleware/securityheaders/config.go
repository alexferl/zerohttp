package securityheaders

import (
	"slices"
	"strings"
)

// https://www.permissionspolicy.com/
var permissionPolicyFeatures = []string{
	"accelerometer=()",
	"autoplay=()",
	"camera=()",
	"cross-origin-isolated=()",
	"display-capture=()",
	"encrypted-media=()",
	"fullscreen=()",
	"geolocation=()",
	"gyroscope=()",
	"keyboard-map=()",
	"magnetometer=()",
	"microphone=()",
	"midi=()",
	"payment=()",
	"picture-in-picture=()",
	"publickey-credentials-get=()",
	"screen-wake-lock=()",
	"sync-xhr=()",
	"usb=()",
	"web-share=()",
	"xr-spatial-tracking=()",
}

// StrictTransportSecurity defines the parameters for HTTP Strict Transport Security (HSTS).
type StrictTransportSecurity struct {
	// MaxAge sets the time, in seconds, that the browser should remember that a site is only to be accessed using HTTPS.
	// A value of 0 disables HSTS.
	// HSTS is opt-in: enable it only after verifying that the site and all
	// subdomains are served exclusively over HTTPS, since browsers cache the
	// policy and it cannot be revoked before MaxAge expires.
	// Default: 0 (disabled)
	MaxAge int

	// ExcludeSubdomains specifies whether the HSTS policy applies to all subdomains.
	// Default: false
	ExcludeSubdomains bool

	// PreloadEnabled adds the preload directive to the header.
	// Default: false
	PreloadEnabled bool
}

// DefaultStrictTransportSecurity returns the default HSTS configuration.
// Each call returns a fresh copy so callers cannot change package defaults.
func DefaultStrictTransportSecurity() StrictTransportSecurity {
	return StrictTransportSecurity{
		MaxAge:            0, // Disabled by default
		ExcludeSubdomains: false,
		PreloadEnabled:    false,
	}
}

// WithDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c StrictTransportSecurity) withDefaults() StrictTransportSecurity {
	d := DefaultStrictTransportSecurity()
	if c.MaxAge != 0 {
		d.MaxAge = c.MaxAge
	}
	if c.ExcludeSubdomains {
		d.ExcludeSubdomains = true
	}
	if c.PreloadEnabled {
		d.PreloadEnabled = true
	}
	return d
}

// cspNonceContextKey is the context key type for CSP nonce values.
type cspNonceContextKey struct{}

// CSPNonceContextKey is the context key for CSP nonces.
var CSPNonceContextKey = cspNonceContextKey{}

const (
	// CSPNoncePlaceholder is the placeholder string replaced with the actual nonce
	CSPNoncePlaceholder = "{{nonce}}"
)

// Config allows customization of security headers
type Config struct {
	// ContentSecurityPolicy sets the `Content-Security-Policy` header.
	// Use "{{nonce}}" placeholder to enable nonce generation (e.g., script-src 'nonce-{{nonce}}').
	// Default: "default-src 'none'; script-src 'self'; connect-src 'self'; img-src 'self'; style-src 'self'; frame-ancestors 'self'; form-action 'self';"
	ContentSecurityPolicy string

	// ContentSecurityPolicyReportOnly sets the policy in report-only mode.
	// Default: false
	ContentSecurityPolicyReportOnly bool

	// ContentSecurityPolicyNonceEnabled generates a unique nonce per request when true.
	// The nonce replaces "{{nonce}}" in the CSP header and is stored in context.
	// Default: false
	ContentSecurityPolicyNonceEnabled bool

	// ContentSecurityPolicyNonceContextKey overrides the default context key for storing the nonce.
	// Default: CSPNonceContextKey
	ContentSecurityPolicyNonceContextKey any

	// CrossOriginEmbedderPolicy sets the `Cross-Origin-Embedder-Policy` header.
	// Default: "require-corp"
	CrossOriginEmbedderPolicy string

	// CrossOriginOpenerPolicy sets the `Cross-Origin-Opener-Policy` header.
	// Default: "same-origin"
	CrossOriginOpenerPolicy string

	// CrossOriginResourcePolicy sets the `Cross-Origin-Resource-Policy` header.
	// Default: "same-origin"
	CrossOriginResourcePolicy string

	// PermissionsPolicy sets the `Permissions-Policy` header.
	// Default: permission policy features (accelerometer, camera, geolocation, etc.)
	PermissionsPolicy string

	// ReferrerPolicy sets the `Referrer-Policy` header.
	// Default: "no-referrer"
	ReferrerPolicy string

	// Server sets the `Server` header. Use empty string to hide server info.
	// Default: "" (hidden)
	Server string

	// StrictTransportSecurity configures HSTS header.
	// Default: MaxAge=0 (disabled), ExcludeSubdomains=false, PreloadEnabled=false
	StrictTransportSecurity StrictTransportSecurity

	// XContentTypeOptions sets the `X-Content-Type-Options` header.
	// Default: "nosniff"
	XContentTypeOptions string

	// XFrameOptions sets the `X-Frame-Options` header.
	// Default: "DENY"
	XFrameOptions string

	// DisableHeaders lists header names to omit, even when their value is set.
	// Names are compared case-insensitively. This is useful for disabling a
	// secure-by-default header without clearing its configured value.
	// Default: []
	DisableHeaders []string

	// ExcludedPaths contains paths to skip security headers.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where security headers are explicitly applied.
	// If set, security headers will only be set for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, security headers apply to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns the default values for security headers configuration.
func DefaultConfig() Config {
	return Config{
		ContentSecurityPolicy:     "default-src 'none'; script-src 'self'; connect-src 'self'; img-src 'self'; style-src 'self'; frame-ancestors 'self'; form-action 'self';",
		CrossOriginEmbedderPolicy: "require-corp",
		CrossOriginOpenerPolicy:   "same-origin",
		CrossOriginResourcePolicy: "same-origin",
		PermissionsPolicy:         strings.Join(permissionPolicyFeatures, ", "),
		ReferrerPolicy:            "no-referrer",
		StrictTransportSecurity:   DefaultStrictTransportSecurity(),
		XContentTypeOptions:       "nosniff",
		XFrameOptions:             "DENY",
		DisableHeaders:            []string{},
		ExcludedPaths:             []string{},
		IncludedPaths:             []string{},
	}
}

// WithDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) WithDefaults() Config {
	d := DefaultConfig()
	if c.ContentSecurityPolicy != "" {
		d.ContentSecurityPolicy = c.ContentSecurityPolicy
	}
	if c.ContentSecurityPolicyReportOnly {
		d.ContentSecurityPolicyReportOnly = true
	}
	if c.ContentSecurityPolicyNonceEnabled {
		d.ContentSecurityPolicyNonceEnabled = true
	}
	if c.ContentSecurityPolicyNonceContextKey != nil {
		d.ContentSecurityPolicyNonceContextKey = c.ContentSecurityPolicyNonceContextKey
	}
	if c.CrossOriginEmbedderPolicy != "" {
		d.CrossOriginEmbedderPolicy = c.CrossOriginEmbedderPolicy
	}
	if c.CrossOriginOpenerPolicy != "" {
		d.CrossOriginOpenerPolicy = c.CrossOriginOpenerPolicy
	}
	if c.CrossOriginResourcePolicy != "" {
		d.CrossOriginResourcePolicy = c.CrossOriginResourcePolicy
	}
	if c.PermissionsPolicy != "" {
		d.PermissionsPolicy = c.PermissionsPolicy
	}
	if c.ReferrerPolicy != "" {
		d.ReferrerPolicy = c.ReferrerPolicy
	}
	if c.Server != "" {
		d.Server = c.Server
	}
	d.StrictTransportSecurity = c.StrictTransportSecurity.withDefaults()
	if c.XContentTypeOptions != "" {
		d.XContentTypeOptions = c.XContentTypeOptions
	}
	if c.XFrameOptions != "" {
		d.XFrameOptions = c.XFrameOptions
	}
	if c.DisableHeaders != nil {
		d.DisableHeaders = slices.Clone(c.DisableHeaders)
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}
