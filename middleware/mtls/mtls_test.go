package mtls

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func testClientCert(serial int64) *x509.Certificate {
	now := time.Now()
	return &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: "client"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
}

func testRequest(cert *x509.Certificate, verified bool) *http.Request {
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	req.TLS = &tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{cert},
	}
	if verified {
		req.TLS.VerifiedChains = [][]*x509.Certificate{{cert}}
	}
	return req
}

type testCA struct {
	cert *x509.Certificate
	key  crypto.Signer
}

func newTestCA(t *testing.T) *testCA {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	zhtest.AssertNoError(t, err)
	return newTestCAWithKey(t, key)
}

func newTestCAWithKey(t *testing.T, key crypto.Signer) *testCA {
	t.Helper()

	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	caDER, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	zhtest.AssertNoError(t, err)

	ca, err := x509.ParseCertificate(caDER)
	zhtest.AssertNoError(t, err)

	return &testCA{cert: ca, key: key}
}

func (ca *testCA) issuers() []*x509.Certificate {
	return []*x509.Certificate{ca.cert}
}

func (ca *testCA) crl(t *testing.T, nextUpdate time.Time, revoked ...int64) []byte {
	t.Helper()

	entries := make([]x509.RevocationListEntry, 0, len(revoked))
	for _, serial := range revoked {
		entries = append(entries, x509.RevocationListEntry{
			SerialNumber:   big.NewInt(serial),
			RevocationTime: time.Now().Add(-time.Minute),
		})
	}

	crlDER, err := x509.CreateRevocationList(rand.Reader, &x509.RevocationList{
		Number:                    big.NewInt(1),
		ThisUpdate:                nextUpdate.Add(-time.Hour),
		NextUpdate:                nextUpdate,
		RevokedCertificateEntries: entries,
	}, ca.cert, ca.key)
	zhtest.AssertNoError(t, err)

	return pem.EncodeToMemory(&pem.Block{Type: "X509 CRL", Bytes: crlDER})
}

type certHandler struct {
	called bool
	cert   *x509.Certificate
	cn     string
	cnOK   bool
}

func (h *certHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.called = true
	h.cert, _ = CertificateFromContext(r.Context())
	h.cn, h.cnOK = CommonNameFromContext(r.Context())
	w.WriteHeader(http.StatusOK)
}

func TestMTLS_AllowsVerifiedCertificate(t *testing.T) {
	handler := &certHandler{}
	cert := testClientCert(1)
	req := testRequest(cert, true)
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertTrue(t, handler.called)
	zhtest.AssertEqual(t, "client", handler.cert.Subject.CommonName)
	zhtest.AssertTrue(t, handler.cnOK)
	zhtest.AssertEqual(t, "client", handler.cn)
}

func TestMTLS_MissingTLS(t *testing.T) {
	handler := &certHandler{}
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
	zhtest.AssertWith(t, w).IsProblemDetail()
	zhtest.AssertWith(t, w).ProblemDetailDetail("client certificate required")
	zhtest.AssertFalse(t, handler.called)
}

func TestMTLS_MissingPeerCertificate(t *testing.T) {
	handler := &certHandler{}
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	req.TLS = &tls.ConnectionState{}
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
	zhtest.AssertFalse(t, handler.called)
}

func TestMTLS_UnverifiedRejected(t *testing.T) {
	handler := &certHandler{}
	req := testRequest(testClientCert(1), false)
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
	zhtest.AssertFalse(t, handler.called)
}

func TestMTLS_AllowUnverified(t *testing.T) {
	handler := &certHandler{}
	req := testRequest(testClientCert(1), false)
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		AllowUnverified: true,
	}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertTrue(t, handler.called)
}

func TestMTLS_RevokedCertificate(t *testing.T) {
	ca := newTestCA(t)
	crl := ca.crl(t, time.Now().Add(time.Hour), 7)

	handler := &certHandler{}
	req := testRequest(testClientCert(7), true)
	w := zhtest.TestMiddlewareWithHandler(New(Config{CRL: crl, CRLIssuers: ca.issuers()}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
	zhtest.AssertWith(t, w).ProblemDetailDetail("client certificate revoked")
	zhtest.AssertFalse(t, handler.called)

	handler = &certHandler{}
	req = testRequest(testClientCert(8), true)
	w = zhtest.TestMiddlewareWithHandler(New(Config{CRL: crl, CRLIssuers: ca.issuers()}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertTrue(t, handler.called)
}

func TestMTLS_DERCRL(t *testing.T) {
	ca := newTestCA(t)
	pemCRL := ca.crl(t, time.Now().Add(time.Hour), 7)
	block, _ := pem.Decode(pemCRL)

	handler := &certHandler{}
	req := testRequest(testClientCert(7), true)
	w := zhtest.TestMiddlewareWithHandler(New(Config{CRL: block.Bytes, CRLIssuers: ca.issuers()}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
}

func TestMTLS_ExpiredCRL(t *testing.T) {
	ca := newTestCA(t)
	crl := ca.crl(t, time.Now().Add(-time.Hour), 7)

	handler := &certHandler{}
	req := testRequest(testClientCert(8), true)
	w := zhtest.TestMiddlewareWithHandler(New(Config{CRL: crl, CRLIssuers: ca.issuers()}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
	zhtest.AssertWith(t, w).ProblemDetailDetail("client certificate revocation list expired")
	zhtest.AssertFalse(t, handler.called)

	handler = &certHandler{}
	req = testRequest(testClientCert(8), true)
	w = zhtest.TestMiddlewareWithHandler(New(Config{
		CRL:             crl,
		CRLIssuers:      ca.issuers(),
		AllowExpiredCRL: true,
	}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertTrue(t, handler.called)
}

func TestMTLS_CRLFileReload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "crl.pem")

	writeCRL := func(data []byte, modTime time.Time) {
		t.Helper()
		zhtest.AssertNoError(t, os.WriteFile(path, data, 0o600))
		zhtest.AssertNoError(t, os.Chtimes(path, modTime, modTime))
	}

	base := time.Now().Add(-time.Hour)
	ca := newTestCA(t)
	writeCRL(ca.crl(t, time.Now().Add(time.Hour), 7), base)

	middleware := New(Config{
		CRLFile:           path,
		CRLIssuers:        ca.issuers(),
		CRLReloadInterval: time.Nanosecond,
	})

	handler := &certHandler{}
	w := zhtest.TestMiddlewareWithHandler(middleware, handler, testRequest(testClientCert(7), true))
	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
	zhtest.AssertFalse(t, handler.called)

	// Replace the CRL: serial 7 is no longer revoked, serial 8 is.
	writeCRL(ca.crl(t, time.Now().Add(time.Hour), 8), base.Add(time.Minute))

	handler = &certHandler{}
	w = zhtest.TestMiddlewareWithHandler(middleware, handler, testRequest(testClientCert(7), true))
	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertTrue(t, handler.called)

	handler = &certHandler{}
	w = zhtest.TestMiddlewareWithHandler(middleware, handler, testRequest(testClientCert(8), true))
	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
	zhtest.AssertFalse(t, handler.called)
}

func TestMTLS_InvalidCRLPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		New(Config{CRL: []byte("not a crl"), AllowUnverifiedCRL: true})
	})

	zhtest.AssertPanic(t, func() {
		New(Config{CRLFile: filepath.Join(t.TempDir(), "missing.pem"), AllowUnverifiedCRL: true})
	})
}

func TestMTLS_ExcludedPaths(t *testing.T) {
	handler := &certHandler{}
	req := zhtest.NewRequest(http.MethodGet, "/health").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		ExcludedPaths: []string{"/health"},
	}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertTrue(t, handler.called)
}

func TestMTLS_IncludedPaths(t *testing.T) {
	handler := &certHandler{}
	req := zhtest.NewRequest(http.MethodGet, "/other").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		IncludedPaths: []string{"/api/"},
	}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertTrue(t, handler.called)

	handler = &certHandler{}
	req = zhtest.NewRequest(http.MethodGet, "/api/users").Build()
	w = zhtest.TestMiddlewareWithHandler(New(Config{
		IncludedPaths: []string{"/api/"},
	}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
	zhtest.AssertFalse(t, handler.called)
}

func TestMTLS_ExcludedFunc(t *testing.T) {
	handler := &certHandler{}
	req := zhtest.NewRequest(http.MethodGet, "/").WithHeader("X-Skip", "1").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		ExcludedFunc: func(r *http.Request) bool { return r.Header.Get("X-Skip") == "1" },
	}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertTrue(t, handler.called)
}

func TestMTLS_PathConfigConflict(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		New(Config{
			ExcludedPaths: []string{"/a"},
			IncludedPaths: []string{"/b"},
		})
	})
}

func TestMTLS_CustomStatusAndMessage(t *testing.T) {
	handler := &certHandler{}
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		StatusCode: http.StatusUnauthorized,
		Message:    "certificate missing",
	}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusUnauthorized)
	zhtest.AssertWith(t, w).ProblemDetailDetail("certificate missing")
}

func TestCertificateFromContext(t *testing.T) {
	var nilCtx context.Context

	_, ok := CertificateFromContext(nilCtx)
	zhtest.AssertFalse(t, ok)

	_, ok = CertificateFromContext(zhtest.NewRequest(http.MethodGet, "/").Build().Context())
	zhtest.AssertFalse(t, ok)

	cn, ok := CommonNameFromContext(nilCtx)
	zhtest.AssertFalse(t, ok)
	zhtest.AssertEqual(t, "", cn)
}

func TestMTLS_NilSerialNumber(t *testing.T) {
	ca := newTestCA(t)
	crl := ca.crl(t, time.Now().Add(time.Hour), 7)

	now := time.Now()
	handler := &certHandler{}
	req := testRequest(&x509.Certificate{
		Subject:   pkix.Name{CommonName: "client"},
		NotBefore: now.Add(-time.Hour),
		NotAfter:  now.Add(time.Hour),
	}, true)
	w := zhtest.TestMiddlewareWithHandler(New(Config{CRL: crl, CRLIssuers: ca.issuers()}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertTrue(t, handler.called)
}

func TestMTLS_CRLFileReloadDisabled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "crl.pem")

	ca := newTestCA(t)
	zhtest.AssertNoError(t, os.WriteFile(path, ca.crl(t, time.Now().Add(time.Hour), 7), 0o600))

	middleware := New(Config{
		CRLFile:           path,
		CRLIssuers:        ca.issuers(),
		CRLReloadInterval: -1,
	})

	// This replacement must not be picked up.
	zhtest.AssertNoError(t, os.WriteFile(path, ca.crl(t, time.Now().Add(time.Hour), 8), 0o600))
	newTime := time.Now().Add(time.Hour)
	zhtest.AssertNoError(t, os.Chtimes(path, newTime, newTime))

	handler := &certHandler{}
	w := zhtest.TestMiddlewareWithHandler(middleware, handler, testRequest(testClientCert(7), true))
	zhtest.AssertWith(t, w).Status(http.StatusForbidden)

	handler = &certHandler{}
	w = zhtest.TestMiddlewareWithHandler(middleware, handler, testRequest(testClientCert(8), true))
	zhtest.AssertWith(t, w).Status(http.StatusOK)
}

func TestMTLS_CRLFileReloadThrottled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "crl.pem")

	ca := newTestCA(t)
	zhtest.AssertNoError(t, os.WriteFile(path, ca.crl(t, time.Now().Add(time.Hour), 7), 0o600))

	middleware := New(Config{
		CRLFile:           path,
		CRLIssuers:        ca.issuers(),
		CRLReloadInterval: time.Hour,
	})

	// The first request records the check time, so the rewrite below is
	// throttled.
	handler := &certHandler{}
	w := zhtest.TestMiddlewareWithHandler(middleware, handler, testRequest(testClientCert(8), true))
	zhtest.AssertWith(t, w).Status(http.StatusOK)

	zhtest.AssertNoError(t, os.WriteFile(path, ca.crl(t, time.Now().Add(time.Hour), 8), 0o600))
	newTime := time.Now().Add(time.Hour)
	zhtest.AssertNoError(t, os.Chtimes(path, newTime, newTime))

	handler = &certHandler{}
	w = zhtest.TestMiddlewareWithHandler(middleware, handler, testRequest(testClientCert(7), true))
	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
}

func TestMTLS_CRLFileMissingAfterStartup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "crl.pem")

	ca := newTestCA(t)
	zhtest.AssertNoError(t, os.WriteFile(path, ca.crl(t, time.Now().Add(time.Hour), 7), 0o600))

	middleware := New(Config{
		CRLFile:           path,
		CRLIssuers:        ca.issuers(),
		CRLReloadInterval: time.Nanosecond,
	})

	zhtest.AssertNoError(t, os.Remove(path))

	handler := &certHandler{}
	w := zhtest.TestMiddlewareWithHandler(middleware, handler, testRequest(testClientCert(7), true))
	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
}

func TestMTLS_CRLFileInvalidReload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "crl.pem")

	ca := newTestCA(t)
	zhtest.AssertNoError(t, os.WriteFile(path, ca.crl(t, time.Now().Add(time.Hour), 7), 0o600))

	middleware := New(Config{
		CRLFile:           path,
		CRLIssuers:        ca.issuers(),
		CRLReloadInterval: time.Nanosecond,
	})

	zhtest.AssertNoError(t, os.WriteFile(path, []byte("not a crl"), 0o600))
	newTime := time.Now().Add(time.Hour)
	zhtest.AssertNoError(t, os.Chtimes(path, newTime, newTime))

	// The old CRL is kept when a reload fails.
	handler := &certHandler{}
	w := zhtest.TestMiddlewareWithHandler(middleware, handler, testRequest(testClientCert(7), true))
	zhtest.AssertWith(t, w).Status(http.StatusForbidden)

	handler = &certHandler{}
	w = zhtest.TestMiddlewareWithHandler(middleware, handler, testRequest(testClientCert(8), true))
	zhtest.AssertWith(t, w).Status(http.StatusOK)
}

func TestMTLS_CRLIssuerRequired(t *testing.T) {
	ca := newTestCA(t)
	crl := ca.crl(t, time.Now().Add(time.Hour), 7)

	zhtest.AssertPanicContains(t, func() {
		New(Config{CRL: crl})
	}, "CRLIssuers is required")
}

func TestMTLS_CRLSignatureVerified(t *testing.T) {
	ca := newTestCA(t)
	other := newTestCA(t)
	crl := ca.crl(t, time.Now().Add(time.Hour), 7)

	zhtest.AssertPanicContains(t, func() {
		New(Config{CRL: crl, CRLIssuers: other.issuers()})
	}, "does not match a configured issuer")
}

func TestMTLS_AllowUnverifiedCRLAcceptsUnsigned(t *testing.T) {
	ca := newTestCA(t)
	crl := ca.crl(t, time.Now().Add(time.Hour), 7)

	handler := &certHandler{}
	req := testRequest(testClientCert(7), true)
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		CRL:                crl,
		AllowUnverifiedCRL: true,
	}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
	zhtest.AssertWith(t, w).ProblemDetailDetail("client certificate revoked")
}

func TestMTLS_CRLFileSameSizeRewriteReloads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "crl.pem")

	// Ed25519 signatures are fixed length, so the two CRLs differ only in the
	// revoked serial and have identical sizes.
	_, key, err := ed25519.GenerateKey(rand.Reader)
	zhtest.AssertNoError(t, err)
	ca := newTestCAWithKey(t, key)

	crl1 := ca.crl(t, time.Now().Add(time.Hour), 7)
	crl2 := ca.crl(t, time.Now().Add(time.Hour), 8)
	zhtest.AssertEqual(t, len(crl1), len(crl2))

	zhtest.AssertNoError(t, os.WriteFile(path, crl1, 0o600))
	info, err := os.Stat(path)
	zhtest.AssertNoError(t, err)

	middleware := New(Config{
		CRLFile:           path,
		CRLIssuers:        ca.issuers(),
		CRLReloadInterval: time.Nanosecond,
	})

	handler := &certHandler{}
	w := zhtest.TestMiddlewareWithHandler(middleware, handler, testRequest(testClientCert(7), true))
	zhtest.AssertWith(t, w).Status(http.StatusForbidden)

	// Rewrite with the same size and restore the original modtime. Only a
	// content comparison can detect this change.
	zhtest.AssertNoError(t, os.WriteFile(path, crl2, 0o600))
	zhtest.AssertNoError(t, os.Chtimes(path, info.ModTime(), info.ModTime()))

	handler = &certHandler{}
	w = zhtest.TestMiddlewareWithHandler(middleware, handler, testRequest(testClientCert(8), true))
	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
	zhtest.AssertFalse(t, handler.called)

	handler = &certHandler{}
	w = zhtest.TestMiddlewareWithHandler(middleware, handler, testRequest(testClientCert(7), true))
	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertTrue(t, handler.called)
}

func TestMTLS_CRLConcurrentChecks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "crl.pem")

	ca := newTestCA(t)
	zhtest.AssertNoError(t, os.WriteFile(path, ca.crl(t, time.Now().Add(time.Hour), 7), 0o600))

	middleware := New(Config{
		CRLFile:           path,
		CRLIssuers:        ca.issuers(),
		CRLReloadInterval: time.Nanosecond,
	})
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 20 {
				req := testRequest(testClientCert(8), true)
				rr := httptest.NewRecorder()
				handler.ServeHTTP(rr, req)
				zhtest.AssertEqual(t, http.StatusOK, rr.Code)
			}
		})
	}
	wg.Wait()
}

func TestMTLS_AllowUnverifiedRejectsExpiredCertificate(t *testing.T) {
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "client"},
		NotBefore:    now.Add(-2 * time.Hour),
		NotAfter:     now.Add(-time.Hour),
	}

	handler := &certHandler{}
	req := testRequest(cert, false)
	w := zhtest.TestMiddlewareWithHandler(New(Config{AllowUnverified: true}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
	zhtest.AssertWith(t, w).ProblemDetailDetail("client certificate is expired or not yet valid")
	zhtest.AssertFalse(t, handler.called)
}

func TestMTLS_AllowUnverifiedRejectsWrongKeyUsage(t *testing.T) {
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "client"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}

	handler := &certHandler{}
	req := testRequest(cert, false)
	w := zhtest.TestMiddlewareWithHandler(New(Config{AllowUnverified: true}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
	zhtest.AssertWith(t, w).ProblemDetailDetail("client certificate is not valid for client authentication")
	zhtest.AssertFalse(t, handler.called)
}

func TestMTLS_ErrorHandler(t *testing.T) {
	var gotErr error
	mw := New(Config{
		ErrorHandler: func(w http.ResponseWriter, r *http.Request) {
			gotErr = GetError(r)
			w.WriteHeader(http.StatusTeapot)
		},
	})

	handler := &certHandler{}
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(mw, handler, req)

	zhtest.AssertEqual(t, http.StatusTeapot, w.Code)
	zhtest.AssertEqual(t, ErrCertificateRequired, gotErr)
	zhtest.AssertFalse(t, handler.called)
}

func TestMTLS_GetErrorWithoutMiddleware(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	zhtest.AssertNil(t, GetError(req))
}
