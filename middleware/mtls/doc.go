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
//	import "github.com/alexferl/zerohttp/middleware/mtls"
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
// is reloaded when it changes, at most once per CRLReloadInterval:
//
//	app.Use(mtls.New(mtls.Config{
//	    CRLFile:           "crl.pem",
//	    CRLReloadInterval: time.Minute,
//	}))
//
// Both PEM and DER encoded CRLs are accepted. An expired CRL rejects requests
// unless AllowExpiredCRL is enabled. The CRL signature is not verified;
// protect the file with filesystem permissions and serve only trusted CRLs.
package mtls
