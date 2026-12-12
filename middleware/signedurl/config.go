package signedurl

import (
	"net/http"
	"slices"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// Config configures signed URL generation and validation.
type Config struct {
	// Secret is the HMAC-SHA256 key used to sign URLs. Required unless
	// Secrets is set. It must be at least 32 bytes. Use the same secret for
	// the code that generates URLs and the middleware that validates them.
	Secret []byte

	// Secrets maps key IDs to HMAC-SHA256 keys for key rotation. When set,
	// generated URLs carry the active key ID in the KeyIDParam query
	// parameter, and URLs signed with any key in the map remain valid until
	// they expire. Each value must be at least 32 bytes. Mutually exclusive
	// with Secret.
	Secrets map[string][]byte

	// ActiveKeyID is the key ID used for new signatures when Secrets is set.
	// It must be present in Secrets.
	ActiveKeyID string

	// KeyIDParam is the query parameter holding the key ID when Secrets is
	// set.
	// Default: "kid"
	KeyIDParam string

	// SignatureParam is the query parameter holding the signature.
	// Default: "sig"
	SignatureParam string

	// ExpiresParam is the query parameter holding the expiry as Unix seconds.
	// Default: "exp"
	ExpiresParam string

	// BindHost includes the request host in the signed payload, so a URL
	// signed for one host cannot be replayed against another.
	// Use a pointer to distinguish between "not set" and explicitly false.
	// Default: true
	BindHost *bool

	// BindScheme includes the URL scheme in the signed payload, so an https
	// URL cannot be replayed over http. Disable it only when the public scheme
	// cannot be determined reliably.
	// Use a pointer to distinguish between "not set" and explicitly false.
	// Default: true
	BindScheme *bool

	// TrustForwardedProto trusts X-Forwarded-Proto when determining the
	// request scheme for signature verification. Enable it only when a
	// trusted proxy sets the header.
	// Default: false
	TrustForwardedProto *bool

	// Leeway allows URLs to be accepted this long after they expire, to
	// tolerate clock skew between systems.
	// Default: 0
	Leeway time.Duration

	// ErrorHandler is called when validation fails. It receives the reason
	// (missing, expired, or invalid).
	// Default: 403 Forbidden with a Problem Details response
	ErrorHandler func(w http.ResponseWriter, r *http.Request, err error)

	// Now overrides the clock. Intended for tests.
	// Default: time.Now
	Now func() time.Time
}

// DefaultConfig returns the default values for signed URL configuration.
func DefaultConfig() Config {
	return Config{
		KeyIDParam:          "kid",
		SignatureParam:      "sig",
		ExpiresParam:        "exp",
		BindHost:            new(true),
		BindScheme:          new(true),
		TrustForwardedProto: new(false),
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Secret != nil {
		d.Secret = slices.Clone(c.Secret)
	}
	if c.Secrets != nil {
		d.Secrets = make(map[string][]byte, len(c.Secrets))
		for id, secret := range c.Secrets {
			d.Secrets[id] = slices.Clone(secret)
		}
	}
	if c.ActiveKeyID != "" {
		d.ActiveKeyID = c.ActiveKeyID
	}
	if c.KeyIDParam != "" {
		d.KeyIDParam = c.KeyIDParam
	}
	if c.SignatureParam != "" {
		d.SignatureParam = c.SignatureParam
	}
	if c.ExpiresParam != "" {
		d.ExpiresParam = c.ExpiresParam
	}
	if c.BindHost != nil {
		d.BindHost = zconfig.ClonePtr(c.BindHost)
	}
	if c.BindScheme != nil {
		d.BindScheme = zconfig.ClonePtr(c.BindScheme)
	}
	if c.TrustForwardedProto != nil {
		d.TrustForwardedProto = zconfig.ClonePtr(c.TrustForwardedProto)
	}
	if c.Leeway != 0 {
		d.Leeway = c.Leeway
	}
	if c.ErrorHandler != nil {
		d.ErrorHandler = c.ErrorHandler
	}
	if c.Now != nil {
		d.Now = c.Now
	}
	return d
}

func normalizeConfig(c Config) Config {
	if c.KeyIDParam == "" {
		c.KeyIDParam = DefaultConfig().KeyIDParam
	}
	if c.SignatureParam == "" {
		c.SignatureParam = DefaultConfig().SignatureParam
	}
	if c.ExpiresParam == "" {
		c.ExpiresParam = DefaultConfig().ExpiresParam
	}
	if c.BindHost == nil {
		c.BindHost = new(true)
	}
	if c.BindScheme == nil {
		c.BindScheme = new(true)
	}
	if c.TrustForwardedProto == nil {
		c.TrustForwardedProto = new(false)
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return c
}
