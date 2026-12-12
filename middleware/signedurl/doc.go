// Package signedurl provides HMAC-signed URL generation and validation.
//
// A signed URL carries an expiry and a signature over the request method, the
// scheme, the host, the path, the remaining query parameters, and the expiry.
// Possession of a valid URL grants access until it expires, which makes signed
// URLs useful for downloads, direct uploads, and share links where the client
// has no session or credentials.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/signedurl"
//
//	cfg := signedurl.Config{Secret: secret} // at least 32 random bytes
//	signer := signedurl.NewSigner(cfg)
//
//	// Protect a route group.
//	app.Group(func(g zh.Router) {
//	    g.Use(signer.Middleware())
//	    g.GET("/files/{name}", serveFile)
//	})
//
//	// Generate a link for a signed-in user.
//	link, err := signer.Sign(
//	    "https://example.com/files/report.pdf",
//	    http.MethodGet,
//	    time.Now().Add(time.Hour),
//	)
//
// # Validation
//
// Requests missing the expiry or signature, carrying an expired URL, or
// carrying a signature that does not match receive 403 Forbidden with a
// Problem Details response. On success, the expiry and signature parameters
// are removed before the handler runs, without re-encoding the rest of the
// query, so they do not reach caches or upstream services.
//
// The signature is bound to the HTTP method, scheme, and host by default. A
// URL signed for a GET cannot be replayed as a DELETE, an https URL cannot be
// replayed over http, and a URL signed for one host cannot be used against
// another. Disable host or scheme binding when the public host or scheme
// differs from what the server sees, for example behind a proxy that rewrites
// Host. A TLS-terminating proxy can enable TrustForwardedProto instead of
// disabling scheme binding. Leeway tolerates clock skew between systems.
//
// Rejected requests increment signedurl_rejected_total with a reason label of
// "missing", "expired", or "invalid".
//
// # Key Rotation
//
// Set Secrets and ActiveKeyID to rotate keys without invalidating outstanding
// links. New links carry the active key ID in the KeyIDParam query parameter,
// and links signed with any key still in the map remain valid until they
// expire. Remove a key from Secrets to invalidate its links immediately.
//
// # Security
//
// Anyone with the link has access until it expires. Use short lifetimes, serve
// signed URLs over HTTPS, and rotate the secret if a link must be revoked
// before its expiry. Signed URLs do not replace authentication for sensitive
// or state-changing endpoints.
//
// Secrets must be at least 32 bytes. The minimum is a floor against weak
// configuration, not a measure of entropy. Use random keys from a secret
// manager.
package signedurl
