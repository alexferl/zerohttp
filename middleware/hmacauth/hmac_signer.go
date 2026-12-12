package hmacauth

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// defaultSignerMaxBodySize is the maximum body size the Signer reads to
// compute a payload hash. SetMaxBodySize can raise or lower it.
const defaultSignerMaxBodySize int64 = 10 << 20

// Query parameter names used by the presigned URL format. They are owned by
// this package because only the HMAC authenticator and signer read or write
// them.
const (
	QueryAlgorithm     = "X-HMAC-Algorithm"
	QueryCredential    = "X-HMAC-Credential"
	QuerySignedHeaders = "X-HMAC-SignedHeaders"
	QuerySignature     = "X-HMAC-Signature"
)

// Signer provides client-side request signing for HMAC authentication
type Signer struct {
	accessKeyID          string
	secretKey            string
	algorithm            HashAlgorithm
	allowUnsignedPayload bool
	headersToSign        []string
	maxBodySize          int64
}

// NewSigner creates a new HMAC signer with the given credentials
// Defaults to HMAC-SHA256 algorithm
func NewSigner(accessKeyID, secretKey string) *Signer {
	return &Signer{
		accessKeyID: accessKeyID,
		secretKey:   secretKey,
		algorithm:   SHA256,
		maxBodySize: defaultSignerMaxBodySize,
	}
}

// NewSignerWithAlgorithm creates a signer with a specific algorithm.
// It panics when the algorithm is not one of SHA256, SHA384, or SHA512.
func NewSignerWithAlgorithm(accessKeyID, secretKey string, algorithm HashAlgorithm) *Signer {
	if !algorithm.valid() {
		panic(fmt.Sprintf("HMAC signer: unsupported algorithm %q", algorithm))
	}

	minLength := 32 // Minimum for SHA256
	switch algorithm {
	case SHA384:
		minLength = 48
	case SHA512:
		minLength = 64
	}
	if len(secretKey) < minLength {
		panic(fmt.Sprintf("HMAC secret key must be at least %d bytes for %s, got %d bytes", minLength, algorithm, len(secretKey)))
	}
	return &Signer{
		accessKeyID: accessKeyID,
		secretKey:   secretKey,
		algorithm:   algorithm,
		maxBodySize: defaultSignerMaxBodySize,
	}
}

// AccessKeyID returns the signer's access key ID
func (s *Signer) AccessKeyID() string {
	return s.accessKeyID
}

// Algorithm returns the signer's algorithm
func (s *Signer) Algorithm() HashAlgorithm {
	return s.algorithm
}

// SetAllowUnsignedPayload sets whether to use "UNSIGNED-PAYLOAD" for body hash.
// This is useful for streaming large requests where computing body hash is impractical.
func (s *Signer) SetAllowUnsignedPayload(allow bool) {
	s.allowUnsignedPayload = allow
}

// SetHeadersToSign sets the list of header names to include in the signature.
// Headers are signed in the order specified. Use lowercase header names.
// Default: ["host", "x-timestamp", "content-type" (if present)]
func (s *Signer) SetHeadersToSign(headers []string) {
	s.headersToSign = headers
}

// SetMaxBodySize sets the maximum request body size the Signer reads to
// compute the payload hash. A non-positive value restores the default of
// 10 MiB. Signing fails when the body is larger.
func (s *Signer) SetMaxBodySize(maxBodySize int64) {
	if maxBodySize <= 0 {
		maxBodySize = defaultSignerMaxBodySize
	}
	s.maxBodySize = maxBodySize
}

// SignRequest signs an HTTP request with HMAC authentication.
// It adds the Authorization header and X-Timestamp header.
func (s *Signer) SignRequest(req *http.Request) error {
	return s.SignRequestWithTime(req, time.Now().UTC())
}

// SignRequestWithTime signs a request with a specific timestamp.
// Useful for testing or creating pre-signed URLs with specific expiration.
func (s *Signer) SignRequestWithTime(req *http.Request, timestamp time.Time) error {
	signature, signedHeaders, err := s.sign(req, timestamp)
	if err != nil {
		return err
	}

	req.Header.Set(httpx.HeaderAuthorization, s.buildAuthorizationHeader(timestamp, signedHeaders, signature))
	return nil
}

// sign computes the signature and returns the signed-header list so callers can
// advertise exactly the headers that were signed.
func (s *Signer) sign(req *http.Request, timestamp time.Time) ([]byte, []string, error) {
	if req.Host == "" && req.URL != nil {
		req.Host = req.URL.Host
	}

	req.Header.Set(httpx.HeaderXTimestamp, timestamp.Format(time.RFC3339))

	bodyHash, err := s.computeBodyHash(req)
	if err != nil {
		return nil, nil, err
	}
	signedHeaders := s.buildSignedHeadersList(req)
	headers := canonicalHeaders(req, signedHeaders, httpx.HeaderXTimestamp, time.Time{})
	credential := credentialString(s.accessKeyID, timestamp)
	canonicalRequest := buildCanonicalRequest(req, req.URL.Query(), credential, headers, bodyHash)

	return s.computeSignature(canonicalRequest), signedHeaders, nil
}

// GenerateSignature computes the signature and sets the X-Timestamp header.
// The request Host is populated from the URL when it is empty.
// Useful for pre-signed URLs or manual header management.
func (s *Signer) GenerateSignature(req *http.Request, timestamp time.Time) (string, error) {
	signature, _, err := s.sign(req, timestamp)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(signature), nil
}

// PresignURL generates a pre-signed URL with HMAC parameters in query string
func (s *Signer) PresignURL(req *http.Request, expiry time.Duration) (string, error) {
	return s.PresignURLWithTime(req, time.Now().UTC().Add(expiry))
}

// PresignURLWithTime generates a pre-signed URL with specific expiration time
func (s *Signer) PresignURLWithTime(req *http.Request, expiresAt time.Time) (string, error) {
	signature, signedHeaders, err := s.sign(req, expiresAt)
	if err != nil {
		return "", err
	}

	u := req.URL
	q := u.Query()
	q.Set(QueryAlgorithm, "HMAC-"+string(s.algorithm))
	q.Set(QueryCredential, credentialString(s.accessKeyID, expiresAt))
	q.Set(QuerySignedHeaders, strings.Join(signedHeaders, ";"))
	q.Set(QuerySignature, base64.StdEncoding.EncodeToString(signature))
	u.RawQuery = q.Encode()

	return u.String(), nil
}

// computeBodyHash computes the hash of the request body.
// Returns "UNSIGNED-PAYLOAD" if allowUnsignedPayload is set.
func (s *Signer) computeBodyHash(req *http.Request) (string, error) {
	if s.allowUnsignedPayload {
		return "UNSIGNED-PAYLOAD", nil
	}

	var h hash.Hash
	switch s.algorithm {
	case SHA256:
		h = sha256.New()
	case SHA384:
		h = sha512.New384()
	case SHA512:
		h = sha512.New()
	default:
		return "", fmt.Errorf("HMAC signer: unsupported algorithm %q", s.algorithm)
	}

	if req.Body != nil {
		maxBodySize := s.maxBodySize
		if maxBodySize <= 0 {
			maxBodySize = defaultSignerMaxBodySize
		}

		// Read one extra byte to detect an oversized body.
		body, err := io.ReadAll(io.LimitReader(req.Body, maxBodySize+1))
		if err != nil {
			return "", fmt.Errorf("read request body: %w", err)
		}
		if int64(len(body)) > maxBodySize {
			return "", fmt.Errorf("request body exceeds %d bytes", maxBodySize)
		}

		h.Write(body)
		// Restore body for the actual request without copying it through a string.
		req.Body = io.NopCloser(bytes.NewReader(body))
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

// buildSignedHeadersList builds the list of headers to sign
// If headersToSign is set, uses that list; otherwise uses defaults
func (s *Signer) buildSignedHeadersList(req *http.Request) []string {
	if len(s.headersToSign) > 0 {
		var headers []string
		for _, h := range s.headersToSign {
			h = strings.ToLower(strings.TrimSpace(h))
			if h == "host" {
				headers = append(headers, h)
				continue
			}
			if req.Header.Get(h) != "" {
				headers = append(headers, h)
			}
		}
		return headers
	}

	headers := []string{"host", "x-timestamp"}

	if req.Header.Get(httpx.HeaderContentType) != "" {
		headers = append(headers, "content-type")
	}

	return headers
}

// buildCanonicalQueryString builds the canonical query string.
func (s *Signer) buildCanonicalQueryString(values url.Values) string {
	return buildCanonicalQueryString(values)
}

// computeSignature computes the HMAC signature
func (s *Signer) computeSignature(canonicalRequest string) []byte {
	return computeHMACSignature(s.secretKey, canonicalRequest, s.algorithm)
}

// buildAuthorizationHeader builds the Authorization header value
func (s *Signer) buildAuthorizationHeader(timestamp time.Time, signedHeaders []string, signature []byte) string {
	algo := "HMAC-" + string(s.algorithm)
	credential := credentialString(s.accessKeyID, timestamp)
	signedHeadersStr := strings.Join(signedHeaders, ";")
	sigB64 := base64.StdEncoding.EncodeToString(signature)

	return algo + " " +
		"Credential=" + credential + ", " +
		"SignedHeaders=" + signedHeadersStr + ", " +
		"Signature=" + sigB64
}
