// Package mtls provides mutual TLS client certificate middleware.
//
// The middleware requires a verified client certificate, optionally checks it
// against a certificate revocation list (CRL), and exposes the certificate to
// handlers through the request context.
//
// # Server configuration
//
// The TLS handshake must request client certificates. Configure the server's
// TLS settings with a client authentication policy and the CA pool used to
// verify client certificates:
//
//	caPEM, _ := os.ReadFile("ca.pem")
//	clientCAs := x509.NewCertPool()
//	clientCAs.AppendCertsFromPEM(caPEM)
//
//	app := zh.New(zh.Config{
//	    TLS: zh.TLSConfig{
//	        CertFile:   "server.pem",
//	        KeyFile:    "server.key",
//	        ClientAuth: tls.RequireAndVerifyClientCert,
//	        ClientCAs:  clientCAs,
//	    },
//	})
//
// # Middleware
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/mtls"
//
//	app.Use(mtls.New())
//
// Handlers read the client identity from the request context:
//
//	func handler(w http.ResponseWriter, r *http.Request) error {
//	    cert, ok := mtls.CertificateFromContext(r.Context())
//	    if !ok {
//	        return zh.NewProblemDetail(http.StatusForbidden, "client certificate required")
//	    }
//	    return zh.Render.JSON(w, http.StatusOK, zh.M{"subject": cert.Subject.CommonName})
//	}
//
// # Revocation
//
// Set CRLFile to check client certificates against a revocation list. The file
// is reloaded when its contents change, at most once per CRLReloadInterval:
//
//	ca, _ := x509.ParseCertificate(caDER)
//
//	app.Use(mtls.New(mtls.Config{
//	    CRLFile:           "crl.pem",
//	    CRLIssuers:        []*x509.Certificate{ca},
//	    CRLReloadInterval: time.Minute,
//	}))
//
// Both PEM and DER encoded CRLs are accepted. The CRL signature and issuer are
// verified against CRLIssuers at load time and after every reload. Set
// AllowUnverifiedCRL only when the file is protected by filesystem permissions
// and cannot be replaced by an attacker.
//
// An expired CRL rejects requests unless AllowExpiredCRL is enabled. Reloads
// compare file contents, so a same-size rewrite within the filesystem
// timestamp granularity is still detected. Requests read an immutable
// snapshot, so a reload does not block certificate checks.
package mtls
