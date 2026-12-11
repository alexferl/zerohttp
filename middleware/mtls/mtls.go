package mtls

import (
	"context"
	"crypto/x509"
	"net/http"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/problem"
)

type contextKey struct{}

var certificateKey = contextKey{}

// New creates a mutual TLS middleware with the provided configuration.
//
// The middleware requires a verified client certificate on the request. The
// server must request client certificates during the TLS handshake, for
// example with tls.RequireAndVerifyClientCert and ClientCAs in the server's
// TLS config:
//
//	app := zh.New(zh.Config{
//	    TLS: zh.TLSConfig{
//	        CertFile:   "server.pem",
//	        KeyFile:    "server.key",
//	        ClientAuth: tls.RequireAndVerifyClientCert,
//	        ClientCAs:  clientCAs,
//	    },
//	})
//	app.Use(mtls.New())
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("mtls.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "mTLS")

	var crl *crlChecker
	if c.CRLFile != "" || len(c.CRL) > 0 {
		crl = newCRLChecker(c)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			if c.ExcludedFunc != nil && c.ExcludedFunc(r) {
				next.ServeHTTP(w, r)
				return
			}

			cert, ok := peerCertificate(r, c.AllowUnverified)
			if !ok {
				reject(w, r, c, c.Message)
				return
			}

			if crl != nil {
				revoked, expired := crl.check(time.Now(), cert.SerialNumber)
				if expired {
					reject(w, r, c, "client certificate revocation list expired")
					return
				}
				if revoked {
					reject(w, r, c, "client certificate revoked")
					return
				}
			}

			ctx := context.WithValue(r.Context(), certificateKey, cert)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func peerCertificate(r *http.Request, allowUnverified bool) (*x509.Certificate, bool) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return nil, false
	}
	if !allowUnverified && len(r.TLS.VerifiedChains) == 0 {
		return nil, false
	}
	return r.TLS.PeerCertificates[0], true
}

func reject(w http.ResponseWriter, r *http.Request, c Config, message string) {
	detail := problem.NewDetail(c.StatusCode, message)
	_ = detail.RenderAuto(w, r)
}

// CertificateFromContext returns the verified client certificate stored in
// ctx by the middleware.
func CertificateFromContext(ctx context.Context) (*x509.Certificate, bool) {
	if ctx == nil {
		return nil, false
	}
	cert, ok := ctx.Value(certificateKey).(*x509.Certificate)
	return cert, ok
}

// CommonNameFromContext returns the subject common name of the client
// certificate stored in ctx.
func CommonNameFromContext(ctx context.Context) (string, bool) {
	cert, ok := CertificateFromContext(ctx)
	if !ok {
		return "", false
	}
	return cert.Subject.CommonName, true
}
