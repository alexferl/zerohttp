package mtls

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// Rejection reasons exposed through [GetError].
var (
	// ErrCertificateRequired is set when the request has no verified client
	// certificate.
	ErrCertificateRequired = errors.New("client certificate required")

	// ErrCertificateInvalid is set when the certificate is outside its
	// validity period.
	ErrCertificateInvalid = errors.New("client certificate is expired or not yet valid")

	// ErrCertificateUsage is set when an unverified certificate is not valid
	// for client authentication.
	ErrCertificateUsage = errors.New("client certificate is not valid for client authentication")

	// ErrCRLExpired is set when the configured revocation list has expired.
	ErrCRLExpired = errors.New("client certificate revocation list expired")

	// ErrCertificateRevoked is set when the certificate is revoked.
	ErrCertificateRevoked = errors.New("client certificate revoked")
)

type (
	certificateContextKey struct{}
	errorContextKey       struct{}
)

var (
	certificateKey = certificateContextKey{}

	// ErrorContextKey holds the rejection reason on the request context.
	ErrorContextKey = errorContextKey{}
)

// GetError retrieves the rejection reason from the request.
func GetError(r *http.Request) error {
	err, _ := r.Context().Value(ErrorContextKey).(error)
	return err
}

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

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "mtls")

	if (c.CRLFile != "" || len(c.CRL) > 0) && len(c.CRLIssuers) == 0 && !c.AllowUnverifiedCRL {
		panic("mtls: CRLIssuers is required when a CRL is configured; set AllowUnverifiedCRL only for a trusted local file")
	}

	var crl *crlChecker
	if c.CRLFile != "" || len(c.CRL) > 0 {
		crl = newCRLChecker(c)
	}

	errorHandler := c.ErrorHandler
	if errorHandler == nil {
		errorHandler = defaultErrorHandler(c.StatusCode, c.Message)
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

			cert, err := peerCertificate(r, c.AllowUnverified, time.Now())
			if err != nil {
				reject(w, r, errorHandler, err)
				return
			}

			if crl != nil {
				revoked, expired := crl.check(time.Now(), cert.SerialNumber)
				if expired {
					reject(w, r, errorHandler, ErrCRLExpired)
					return
				}
				if revoked {
					reject(w, r, errorHandler, ErrCertificateRevoked)
					return
				}
			}

			ctx := context.WithValue(r.Context(), certificateKey, cert)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func peerCertificate(r *http.Request, allowUnverified bool, now time.Time) (*x509.Certificate, error) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return nil, ErrCertificateRequired
	}
	cert := r.TLS.PeerCertificates[0]
	if !allowUnverified && len(r.TLS.VerifiedChains) == 0 {
		return nil, ErrCertificateRequired
	}
	if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
		return nil, ErrCertificateInvalid
	}
	if allowUnverified && !validClientAuthUsage(cert) {
		return nil, ErrCertificateUsage
	}
	return cert, nil
}

// validClientAuthUsage checks the key usage fields that the TLS handshake
// would otherwise enforce when it verifies the certificate chain.
func validClientAuthUsage(cert *x509.Certificate) bool {
	if cert.KeyUsage != 0 && cert.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return false
	}
	if len(cert.ExtKeyUsage) == 0 {
		return true
	}
	for _, usage := range cert.ExtKeyUsage {
		if usage == x509.ExtKeyUsageAny || usage == x509.ExtKeyUsageClientAuth {
			return true
		}
	}
	return false
}

func reject(w http.ResponseWriter, r *http.Request, errorHandler http.HandlerFunc, err error) {
	ctx := context.WithValue(r.Context(), ErrorContextKey, err)
	errorHandler(w, r.WithContext(ctx))
}

func defaultErrorHandler(statusCode int, message string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		detail := problem.NewDetail(statusCode, rejectionMessage(GetError(r), message))
		_ = detail.RenderAuto(w, r)
	}
}

func rejectionMessage(err error, fallback string) string {
	switch {
	case errors.Is(err, ErrCertificateInvalid):
		return ErrCertificateInvalid.Error()
	case errors.Is(err, ErrCertificateUsage):
		return ErrCertificateUsage.Error()
	case errors.Is(err, ErrCRLExpired):
		return ErrCRLExpired.Error()
	case errors.Is(err, ErrCertificateRevoked):
		return ErrCertificateRevoked.Error()
	default:
		return fallback
	}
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
