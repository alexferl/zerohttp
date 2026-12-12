package securityheaders

import (
	"slices"
	"strings"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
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

	// IncludeSubdomains adds the includeSubDomains directive, applying the
	// policy to every subdomain. Enable it only when every subdomain is served
	// over HTTPS.
	// Default: false
	IncludeSubdomains bool

	// PreloadEnabled adds the preload directive to the header.
	// Default: false
	PreloadEnabled bool
}

// DefaultStrictTransportSecurity returns the default HSTS configuration.
// Each call returns a fresh copy so callers cannot change package defaults.
func DefaultStrictTransportSecurity() StrictTransportSecurity {
	return StrictTransportSecurity{
		MaxAge:            0, // Disabled by default
		IncludeSubdomains: false,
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
	if c.IncludeSubdomains {
		d.IncludeSubdomains = true
	}
	if c.PreloadEnabled {
		d.PreloadEnabled = true
	}
	return d
}

// Key is the context key type for CSP nonce values. It is comparable, so it
// can always be used with context.WithValue. Use distinct Name values for
// distinct keys.
type Key struct {
	Name string
}

// CSPNonceContextKey is the default context key for CSP nonces.
var CSPNonceContextKey = Key{Name: "zerohttp.securityheaders.csp-nonce"}

const (
	// CSPNoncePlaceholder is the placeholder string replaced with the actual nonce
	CSPNoncePlaceholder = "{{nonce}}"
)

// Config allows customization of security headers
type Config struct {
	// ContentSecurityPolicy sets the `Content-Security-Policy` header.
	// Use "{{nonce}}" placeholder to enable nonce generation (e.g., script-src 'nonce-{{nonce}}').
	// Default: "default-src 'none'; script-src 'self'; connect-src 'self'; img-src 'self'; style-src 'self'; base-uri 'none'; object-src 'none'; frame-src 'none'; worker-src 'none'; frame-ancestors 'none'; form-action 'self';"
	ContentSecurityPolicy string

	// ContentSecurityPolicyReportOnly sets the policy in report-only mode.
	// Default: false
	ContentSecurityPolicyReportOnly bool

	// ContentSecurityPolicyNonceEnabled generates a unique nonce per request when true.
	// The nonce replaces "{{nonce}}" in the CSP header and is stored in context.
	// Default: false
	ContentSecurityPolicyNonceEnabled bool

	// ContentSecurityPolicyNonceContextKey overrides the default context key
	// for storing the nonce. Use a Key with a unique Name.
	// Default: CSPNonceContextKey
	ContentSecurityPolicyNonceContextKey Key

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
	// Default: MaxAge=0 (disabled), IncludeSubdomains=false, PreloadEnabled=false
	StrictTransportSecurity StrictTransportSecurity

	// TrustForwardedProto trusts X-Forwarded-Proto and X-Forwarded-Protocol
	// when deciding whether a request is HTTPS. Enable it only when a trusted
	// proxy sets those headers. Otherwise a client can make HSTS appear on a
	// plain HTTP connection.
	// Default: false
	TrustForwardedProto *bool

	// XContentTypeOptions sets the `X-Content-Type-Options` header.
	// Default: "nosniff"
	XContentTypeOptions string

	// XFrameOptions sets the `X-Frame-Options` header.
	// Default: "DENY" (matches the default CSP frame-ancestors 'none')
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
		ContentSecurityPolicy:                "default-src 'none'; script-src 'self'; connect-src 'self'; img-src 'self'; style-src 'self'; base-uri 'none'; object-src 'none'; frame-src 'none'; worker-src 'none'; frame-ancestors 'none'; form-action 'self';",
		ContentSecurityPolicyNonceContextKey: CSPNonceContextKey,
		CrossOriginEmbedderPolicy:            "require-corp",
		CrossOriginOpenerPolicy:              "same-origin",
		CrossOriginResourcePolicy:            "same-origin",
		PermissionsPolicy:                    strings.Join(permissionPolicyFeatures, ", "),
		ReferrerPolicy:                       "no-referrer",
		StrictTransportSecurity:              DefaultStrictTransportSecurity(),
		TrustForwardedProto:                  new(false),
		XContentTypeOptions:                  "nosniff",
		XFrameOptions:                        "DENY",
		DisableHeaders:                       []string{},
		ExcludedPaths:                        []string{},
		IncludedPaths:                        []string{},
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
	if c.ContentSecurityPolicyNonceContextKey != (Key{}) {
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
	if c.TrustForwardedProto != nil {
		d.TrustForwardedProto = zconfig.ClonePtr(c.TrustForwardedProto)
	}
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
