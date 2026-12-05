package mtls

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"sync"
	"time"
)

// crlChecker holds the parsed revocation list and reloads it from disk when
// the file changes.
type crlChecker struct {
	path         string
	interval     time.Duration
	allowExpired bool

	mu         sync.Mutex
	revoked    map[string]struct{}
	nextUpdate time.Time
	modTime    time.Time
	size       int64
	lastCheck  time.Time
}

func newCRLChecker(c Config) *crlChecker {
	checker := &crlChecker{
		path:         c.CRLFile,
		interval:     c.CRLReloadInterval,
		allowExpired: c.AllowExpiredCRL,
	}

	var data []byte
	if c.CRLFile != "" {
		var err error
		data, err = os.ReadFile(c.CRLFile)
		if err != nil {
			panic(fmt.Sprintf("mtls: read CRL file: %v", err))
		}
		if info, err := os.Stat(c.CRLFile); err == nil {
			checker.modTime = info.ModTime()
			checker.size = info.Size()
		}
	} else {
		data = c.CRL
	}

	if err := checker.load(data); err != nil {
		panic(fmt.Sprintf("mtls: parse CRL: %v", err))
	}

	return checker
}

func (c *crlChecker) load(data []byte) error {
	crl, err := parseCRL(data)
	if err != nil {
		return err
	}

	revoked := make(map[string]struct{}, len(crl.RevokedCertificateEntries))
	for _, entry := range crl.RevokedCertificateEntries {
		if entry.SerialNumber != nil {
			revoked[entry.SerialNumber.String()] = struct{}{}
		}
	}

	c.revoked = revoked
	c.nextUpdate = crl.NextUpdate
	return nil
}

// check reports whether serial is revoked or the CRL has expired. It reloads
// the CRL from disk when the configured interval has elapsed and the file
// changed.
func (c *crlChecker) check(now time.Time, serial *big.Int) (revoked, expired bool) {
	c.refresh(now)

	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.allowExpired && !c.nextUpdate.IsZero() && now.After(c.nextUpdate) {
		return false, true
	}

	if serial == nil {
		return false, false
	}
	_, revoked = c.revoked[serial.String()]
	return revoked, false
}

func (c *crlChecker) refresh(now time.Time) {
	if c.path == "" || c.interval < 0 {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.lastCheck.IsZero() && now.Sub(c.lastCheck) < c.interval {
		return
	}
	c.lastCheck = now

	info, err := os.Stat(c.path)
	if err != nil {
		return
	}
	if info.ModTime().Equal(c.modTime) && info.Size() == c.size {
		return
	}

	data, err := os.ReadFile(c.path)
	if err != nil {
		return
	}
	if err := c.load(data); err != nil {
		return
	}

	c.modTime = info.ModTime()
	c.size = info.Size()
}

func parseCRL(data []byte) (*x509.RevocationList, error) {
	if block, _ := pem.Decode(data); block != nil {
		data = block.Bytes
	}
	return x509.ParseRevocationList(data)
}
