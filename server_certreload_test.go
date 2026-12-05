package zerohttp

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/log"
	"github.com/alexferl/zerohttp/zhtest"
)

func writeTestCertPair(t *testing.T, dir, name string, serial int64) (string, string) {
	t.Helper()

	certFile := filepath.Join(dir, name+".pem")
	keyFile := filepath.Join(dir, name+".key")
	writeTestCertPairTo(t, certFile, keyFile, serial, time.Now())
	return certFile, keyFile
}

func writeTestCertPairTo(t *testing.T, certFile, keyFile string, serial int64, modTime time.Time) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	zhtest.AssertNoError(t, err)

	template := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	zhtest.AssertNoError(t, err)

	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	zhtest.AssertNoError(t, err)

	zhtest.AssertNoError(t, os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: der,
	}), 0o600))
	zhtest.AssertNoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: keyDER,
	}), 0o600))
	zhtest.AssertNoError(t, os.Chtimes(certFile, modTime, modTime))
	zhtest.AssertNoError(t, os.Chtimes(keyFile, modTime, modTime))
}

func mustGetCertificate(t *testing.T, r *certReloader) *tls.Certificate {
	t.Helper()
	cert, err := r.GetCertificate(nil)
	zhtest.AssertNoError(t, err)
	return cert
}

func certificateSerial(t *testing.T, cert *tls.Certificate) string {
	t.Helper()
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	zhtest.AssertNoError(t, err)
	return leaf.SerialNumber.String()
}

func TestCertReloader_ReloadsOnChange(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestCertPair(t, dir, "server", 1)

	r, err := newCertReloader(certFile, keyFile, log.NewDefaultLogger())
	zhtest.AssertNoError(t, err)

	zhtest.AssertEqual(t, "1", certificateSerial(t, mustGetCertificate(t, r)))
	zhtest.AssertEqual(t, "1", certificateSerial(t, mustGetCertificate(t, r)))

	writeTestCertPairTo(t, certFile, keyFile, 2, time.Now().Add(time.Minute))
	zhtest.AssertEqual(t, "2", certificateSerial(t, mustGetCertificate(t, r)))
}

func TestCertReloader_KeepsOldCertificateOnError(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestCertPair(t, dir, "server", 1)

	r, err := newCertReloader(certFile, keyFile, log.NewDefaultLogger())
	zhtest.AssertNoError(t, err)

	modTime := time.Now().Add(time.Minute)
	zhtest.AssertNoError(t, os.WriteFile(certFile, []byte("broken"), 0o600))
	zhtest.AssertNoError(t, os.WriteFile(keyFile, []byte("broken"), 0o600))
	zhtest.AssertNoError(t, os.Chtimes(certFile, modTime, modTime))
	zhtest.AssertNoError(t, os.Chtimes(keyFile, modTime, modTime))

	zhtest.AssertEqual(t, "1", certificateSerial(t, mustGetCertificate(t, r)))
}

func TestCertReloader_MissingFilesKeepOldCertificate(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestCertPair(t, dir, "server", 1)

	r, err := newCertReloader(certFile, keyFile, log.NewDefaultLogger())
	zhtest.AssertNoError(t, err)

	zhtest.AssertNoError(t, os.Remove(certFile))
	zhtest.AssertNoError(t, os.Remove(keyFile))

	zhtest.AssertEqual(t, "1", certificateSerial(t, mustGetCertificate(t, r)))
}

func TestCertReloader_InitialLoadError(t *testing.T) {
	dir := t.TempDir()
	certFile := filepath.Join(dir, "broken.pem")
	keyFile := filepath.Join(dir, "broken.key")
	zhtest.AssertNoError(t, os.WriteFile(certFile, []byte("broken"), 0o600))
	zhtest.AssertNoError(t, os.WriteFile(keyFile, []byte("broken"), 0o600))

	_, err := newCertReloader(certFile, keyFile, log.NewDefaultLogger())
	zhtest.AssertError(t, err)
}

func TestServer_LoadTLSCertificate_ReloadEnabled(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestCertPair(t, dir, "server", 1)

	s := New(Config{
		TLS: TLSConfig{
			CertFile:           certFile,
			KeyFile:            keyFile,
			ReloadCertificates: new(true),
		},
	})

	zhtest.AssertNoError(t, s.loadTLSCertificate(certFile, keyFile))
	zhtest.AssertNotNil(t, s.tlsServer.TLSConfig.GetCertificate)
	zhtest.AssertEqual(t, 0, len(s.tlsServer.TLSConfig.Certificates))
}

func TestServer_LoadTLSCertificate_ReloadDisabled(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestCertPair(t, dir, "server", 1)

	s := New(Config{
		TLS: TLSConfig{
			CertFile: certFile,
			KeyFile:  keyFile,
		},
	})

	zhtest.AssertNoError(t, s.loadTLSCertificate(certFile, keyFile))
	zhtest.AssertNil(t, s.tlsServer.TLSConfig.GetCertificate)
	zhtest.AssertEqual(t, 1, len(s.tlsServer.TLSConfig.Certificates))
}

func TestCertReloader_MissingCertKeepsOldCertificate(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestCertPair(t, dir, "server", 1)

	r, err := newCertReloader(certFile, keyFile, log.NewDefaultLogger())
	zhtest.AssertNoError(t, err)

	zhtest.AssertNoError(t, os.Remove(certFile))
	zhtest.AssertEqual(t, "1", certificateSerial(t, mustGetCertificate(t, r)))
}

func TestCertReloader_MissingKeyKeepsOldCertificate(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestCertPair(t, dir, "server", 1)

	r, err := newCertReloader(certFile, keyFile, log.NewDefaultLogger())
	zhtest.AssertNoError(t, err)

	zhtest.AssertNoError(t, os.Remove(keyFile))
	zhtest.AssertEqual(t, "1", certificateSerial(t, mustGetCertificate(t, r)))
}

func TestServer_LoadTLSCertificate_ReloadInitialError(t *testing.T) {
	dir := t.TempDir()
	certFile := filepath.Join(dir, "broken.pem")
	keyFile := filepath.Join(dir, "broken.key")
	zhtest.AssertNoError(t, os.WriteFile(certFile, []byte("broken"), 0o600))
	zhtest.AssertNoError(t, os.WriteFile(keyFile, []byte("broken"), 0o600))

	s := New(Config{
		TLS: TLSConfig{
			CertFile:           certFile,
			KeyFile:            keyFile,
			ReloadCertificates: new(true),
		},
	})

	zhtest.AssertError(t, s.loadTLSCertificate(certFile, keyFile))
}

func TestServer_LoadTLSCertificate_LoadError(t *testing.T) {
	dir := t.TempDir()
	certFile := filepath.Join(dir, "broken.pem")
	keyFile := filepath.Join(dir, "broken.key")
	zhtest.AssertNoError(t, os.WriteFile(certFile, []byte("broken"), 0o600))
	zhtest.AssertNoError(t, os.WriteFile(keyFile, []byte("broken"), 0o600))

	s := New(Config{
		TLS: TLSConfig{
			CertFile: certFile,
			KeyFile:  keyFile,
		},
	})

	zhtest.AssertError(t, s.loadTLSCertificate(certFile, keyFile))
}

func TestServer_CertificateReloadEndToEnd(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestCertPair(t, dir, "server", 1)

	s := New(Config{
		TLS: TLSConfig{
			CertFile:           certFile,
			KeyFile:            keyFile,
			ReloadCertificates: new(true),
		},
	})
	zhtest.AssertNoError(t, s.loadTLSCertificate(certFile, keyFile))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	zhtest.AssertNoError(t, err)

	s.tlsListener = tls.NewListener(ln, s.tlsServer.TLSConfig)
	t.Cleanup(func() {
		_ = s.tlsListener.Close()
		_ = s.tlsServer.Close()
	})

	go func() {
		_ = s.ListenAndServeTLS("", "")
	}()

	peerSerial := func() string {
		t.Helper()
		conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{
			InsecureSkipVerify: true,
		})
		zhtest.AssertNoError(t, err)
		defer func() { _ = conn.Close() }()
		return conn.ConnectionState().PeerCertificates[0].SerialNumber.String()
	}

	zhtest.AssertEqual(t, "1", peerSerial())

	writeTestCertPairTo(t, certFile, keyFile, 2, time.Now().Add(time.Minute))
	zhtest.AssertEqual(t, "2", peerSerial())
}
