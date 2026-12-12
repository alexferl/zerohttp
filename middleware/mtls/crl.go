package mtls

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// crlState is an immutable snapshot of a parsed revocation list. Requests read
// the current snapshot atomically, so a reload never blocks certificate checks.
type crlState struct {
	revoked    map[string]struct{}
	nextUpdate time.Time
}

// crlChecker holds the parsed revocation list and reloads it from disk when
// the file changes.
type crlChecker struct {
	path            string
	interval        time.Duration
	allowExpired    bool
	issuers         []*x509.Certificate
	allowUnverified bool

	state     atomic.Pointer[crlState]
	lastCheck atomic.Int64

	reloadMu sync.Mutex
	hash     [sha256.Size]byte
}

func newCRLChecker(c Config) *crlChecker {
	checker := &crlChecker{
		path:            c.CRLFile,
		interval:        c.CRLReloadInterval,
		allowExpired:    c.AllowExpiredCRL,
		issuers:         c.CRLIssuers,
		allowUnverified: c.AllowUnverifiedCRL,
	}

	var data []byte
	if c.CRLFile != "" {
		var err error
		data, err = os.ReadFile(c.CRLFile)
		if err != nil {
			panic(fmt.Sprintf("mtls: read CRL file: %v", err))
		}
	} else {
		data = c.CRL
	}

	state, err := checker.load(data)
	if err != nil {
		panic(fmt.Sprintf("mtls: parse CRL: %v", err))
	}
	checker.state.Store(state)
	checker.hash = sha256.Sum256(data)

	return checker
}

func (c *crlChecker) load(data []byte) (*crlState, error) {
	crl, err := parseCRL(data)
	if err != nil {
		return nil, err
	}

	if !c.allowUnverified {
		if err := verifyCRLIssuer(crl, c.issuers); err != nil {
			return nil, err
		}
	}

	revoked := make(map[string]struct{}, len(crl.RevokedCertificateEntries))
	for _, entry := range crl.RevokedCertificateEntries {
		if entry.SerialNumber != nil {
			revoked[entry.SerialNumber.String()] = struct{}{}
		}
	}

	return &crlState{
		revoked:    revoked,
		nextUpdate: crl.NextUpdate,
	}, nil
}

// verifyCRLIssuer checks that the CRL issuer name matches a configured issuer
// and that the CRL signature verifies against that issuer's public key.
func verifyCRLIssuer(crl *x509.RevocationList, issuers []*x509.Certificate) error {
	for _, issuer := range issuers {
		if issuer == nil {
			continue
		}
		if !bytes.Equal(crl.RawIssuer, issuer.RawSubject) {
			continue
		}
		if err := crl.CheckSignatureFrom(issuer); err != nil {
			continue
		}
		return nil
	}
	return errors.New("CRL issuer or signature does not match a configured issuer")
}

// check reports whether serial is revoked or the CRL has expired. It reloads
// the CRL from disk when the configured interval has elapsed and the file
// contents changed.
func (c *crlChecker) check(now time.Time, serial *big.Int) (revoked, expired bool) {
	c.refresh(now)

	state := c.state.Load()
	if state == nil {
		return false, false
	}

	if !c.allowExpired && !state.nextUpdate.IsZero() && now.After(state.nextUpdate) {
		return false, true
	}

	if serial == nil {
		return false, false
	}
	_, revoked = state.revoked[serial.String()]
	return revoked, false
}

// refresh reloads the CRL when the interval has elapsed and the file contents
// changed. Requests read the published snapshot without taking reloadMu, and a
// reload already in progress is skipped instead of blocking the request.
func (c *crlChecker) refresh(now time.Time) {
	if c.path == "" || c.interval < 0 {
		return
	}

	last := c.lastCheck.Load()
	if last != 0 && now.Sub(time.Unix(0, last)) < c.interval {
		return
	}
	if !c.reloadMu.TryLock() {
		return
	}
	defer c.reloadMu.Unlock()

	last = c.lastCheck.Load()
	if last != 0 && now.Sub(time.Unix(0, last)) < c.interval {
		return
	}
	c.lastCheck.Store(now.UnixNano())

	data, err := os.ReadFile(c.path)
	if err != nil {
		return
	}

	// Compare contents instead of modtime and size so a same-size rewrite
	// within the filesystem timestamp granularity is still detected.
	sum := sha256.Sum256(data)
	if sum == c.hash {
		return
	}

	state, err := c.load(data)
	if err != nil {
		return
	}
	c.hash = sum
	c.state.Store(state)
}

func parseCRL(data []byte) (*x509.RevocationList, error) {
	if block, _ := pem.Decode(data); block != nil {
		data = block.Bytes
	}
	return x509.ParseRevocationList(data)
}
