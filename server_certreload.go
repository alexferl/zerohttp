package zerohttp

import (
	"crypto/tls"
	"os"
	"sync"
	"time"

	zconfig "github.com/alexferl/zerohttp/internal/config"
	zlog "github.com/alexferl/zerohttp/log"
)

// certReloader serves a certificate from disk and reloads it when the
// certificate or key file changes.
type certReloader struct {
	certFile string
	keyFile  string
	logger   zlog.Logger

	mu       sync.Mutex
	cert     *tls.Certificate
	certMod  time.Time
	keyMod   time.Time
	certSize int64
	keySize  int64
}

func newCertReloader(certFile, keyFile string, logger zlog.Logger) (*certReloader, error) {
	r := &certReloader{
		certFile: certFile,
		keyFile:  keyFile,
		logger:   logger,
	}

	if err := r.reloadLocked(); err != nil {
		return nil, err
	}
	return r, nil
}

// GetCertificate implements tls.Config.GetCertificate.
func (r *certReloader) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.unchanged() {
		return r.cert, nil
	}

	if err := r.reloadLocked(); err != nil {
		r.logger.Error("Failed to reload TLS certificate",
			zlog.E(err),
			zlog.F("cert", r.certFile),
			zlog.F("key", r.keyFile),
		)
		return r.cert, nil
	}

	return r.cert, nil
}

// unchanged reports whether both files still match the cached certificate.
// Caller must hold r.mu.
func (r *certReloader) unchanged() bool {
	certInfo, err := os.Stat(r.certFile)
	if err != nil {
		return false
	}
	keyInfo, err := os.Stat(r.keyFile)
	if err != nil {
		return false
	}

	return certInfo.ModTime().Equal(r.certMod) && certInfo.Size() == r.certSize &&
		keyInfo.ModTime().Equal(r.keyMod) && keyInfo.Size() == r.keySize
}

// reloadLocked loads the certificate pair and records the file metadata.
// Caller must hold r.mu, or must be the constructor.
func (r *certReloader) reloadLocked() error {
	certInfo, err := os.Stat(r.certFile)
	if err != nil {
		return err
	}
	keyInfo, err := os.Stat(r.keyFile)
	if err != nil {
		return err
	}

	cert, err := tls.LoadX509KeyPair(r.certFile, r.keyFile)
	if err != nil {
		return err
	}

	r.cert = &cert
	r.certMod = certInfo.ModTime()
	r.certSize = certInfo.Size()
	r.keyMod = keyInfo.ModTime()
	r.keySize = keyInfo.Size()
	return nil
}

// loadTLSCertificate configures the TLS server's certificate source. When
// certificate reloading is enabled, it installs a GetCertificate hook;
// otherwise it loads the pair once into Certificates.
func (s *Server) loadTLSCertificate(certFile, keyFile string) error {
	if s.tlsServer.TLSConfig == nil {
		s.tlsServer.TLSConfig = &tls.Config{
			MinVersion: tls.VersionTLS13,
		}
	}

	if zconfig.OrDefault(s.tlsOptions.ReloadCertificates, false) &&
		s.tlsServer.TLSConfig.GetCertificate == nil {
		reloader, err := newCertReloader(certFile, keyFile, s.logger)
		if err != nil {
			return err
		}
		s.tlsServer.TLSConfig.GetCertificate = reloader.GetCertificate
		s.tlsServer.TLSConfig.Certificates = nil
		return nil
	}

	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return err
	}
	s.tlsServer.TLSConfig.Certificates = []tls.Certificate{cert}
	return nil
}
