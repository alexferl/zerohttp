package hmacauth

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"strings"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// AuthError represents an HMAC authentication error with RFC 9457 Problem Details
type AuthError struct {
	Type   string
	Title  string
	Status int
	Detail string
}

// Common HMAC auth errors
var (
	errMissingAuth = &AuthError{
		Title:  "Missing Authorization Header",
		Status: http.StatusUnauthorized,
		Detail: "Request is missing the Authorization header",
	}
	errInvalidFormat = &AuthError{
		Title:  "Invalid Authorization Format",
		Status: http.StatusUnauthorized,
		Detail: "Authorization header does not match expected format",
	}
	errInvalidCredentials = &AuthError{
		Title:  "Invalid Credentials",
		Status: http.StatusUnauthorized,
		Detail: "The access key ID was not found or signature is invalid",
	}
	errRequestExpired = &AuthError{
		Title:  "Request Expired",
		Status: http.StatusUnauthorized,
		Detail: "Request timestamp is outside the valid time window",
	}
	errSignatureMismatch = &AuthError{
		Title:  "Signature Mismatch",
		Status: http.StatusUnauthorized,
		Detail: "The provided signature does not match the computed signature",
	}
	errMissingHeader = &AuthError{
		Title:  "Missing Required Header",
		Status: http.StatusUnauthorized,
		Detail: "Request is missing a required header for signature verification",
	}
	errUnsignedHeader = &AuthError{
		Title:  "Unsigned Header",
		Status: http.StatusUnauthorized,
		Detail: "A header that must be signed is not covered by the signature",
	}
)

type (
	// authContextKey is the context key type for HMAC access key ID.
	authContextKey struct{}
	// errorContextKey is the context key type for HMAC auth errors.
	errorContextKey struct{}
)

var (
	// AccessKeyIDContextKey holds the verified access key ID in the request context
	AccessKeyIDContextKey = authContextKey{}
	// ErrorContextKey holds the AuthError in the request context (only set on auth failures)
	ErrorContextKey = errorContextKey{}
)

// GetAccessKeyID retrieves the verified access key ID from the request context.
// Returns empty string if the request was not authenticated with HMAC.
func GetAccessKeyID(r *http.Request) string {
	if accessKeyID, ok := r.Context().Value(AccessKeyIDContextKey).(string); ok {
		return accessKeyID
	}
	return ""
}

// GetError retrieves the HMAC authentication error from the request context.
// Returns nil if there was no authentication error (e.g., success or not an HMAC-authenticated request).
func GetError(r *http.Request) *AuthError {
	if err, ok := r.Context().Value(ErrorContextKey).(*AuthError); ok {
		return err
	}
	return nil
}

// parsedAuth represents the parsed Authorization header
type parsedAuth struct {
	Algorithm   string
	AccessKeyID string
	Timestamp   time.Time
	Headers     []string
	Signature   []byte
	IsPresigned bool // true if auth came from URL query params (presigned URL)
}

// New creates an HMAC authentication middleware with the provided configuration that provides request signing authentication
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("hmacauth.New", cfg); ok {
		c = user.withDefaults()
	}

	if c.CredentialStore == nil {
		panic("HMACAuth: CredentialStore is required")
	}

	if c.Algorithm == "" {
		c.Algorithm = SHA256
	}
	if !c.Algorithm.valid() {
		panic(fmt.Sprintf("HMACAuth: unsupported algorithm %q", c.Algorithm))
	}
	if c.MaxBodySize < 0 {
		panic("HMACAuth: MaxBodySize must not be negative")
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "hmacauth")

	errorHandler := c.ErrorHandler
	if errorHandler == nil {
		errorHandler = defaultHMACErrorHandler
	}

	auditLogger := c.AuditLogger

	requiredHeaders := make([]string, len(c.RequiredHeaders))
	for i, h := range c.RequiredHeaders {
		requiredHeaders[i] = strings.ToLower(strings.TrimSpace(h))
	}

	optionalHeaders := make([]string, 0, len(c.OptionalHeaders))
	for _, h := range c.OptionalHeaders {
		if name := strings.ToLower(strings.TrimSpace(h)); name != "" {
			optionalHeaders = append(optionalHeaders, name)
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			var parsed *parsedAuth
			var err error

			authHeader := r.Header.Get(c.AuthHeaderName)
			if authHeader == "" {
				if c.AllowPresignedURLs {
					parsed, err = parsePresignedURLParams(r)
					if err != nil {
						if auditLogger != nil {
							auditLogger("", time.Time{}, false, "invalid_presigned_url")
						}
						reg.Counter("hmac_auth_requests_total", "result").WithLabelValues("invalid").Inc()
						handleHMACError(w, r, errInvalidFormat, errorHandler)
						return
					}
				} else {
					if auditLogger != nil {
						auditLogger("", time.Time{}, false, "missing_auth")
					}
					reg.Counter("hmac_auth_requests_total", "result").WithLabelValues("missing").Inc()
					handleHMACError(w, r, errMissingAuth, errorHandler)
					return
				}
			} else {
				parsed, err = parseAuthorizationHeader(authHeader, c.TimestampHeader)
			}
			if err != nil {
				if auditLogger != nil {
					auditLogger("", time.Time{}, false, "invalid_format")
				}
				reg.Counter("hmac_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleHMACError(w, r, errInvalidFormat, errorHandler)
				return
			}

			expectedAlgo := "HMAC-" + string(c.Algorithm)
			if !strings.EqualFold(parsed.Algorithm, expectedAlgo) {
				if auditLogger != nil {
					auditLogger(parsed.AccessKeyID, parsed.Timestamp, false, "algorithm_mismatch")
				}
				reg.Counter("hmac_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleHMACError(w, r, errInvalidFormat, errorHandler)
				return
			}

			if hmacErr := validateRequiredHeaders(r, requiredHeaders, parsed.Headers, c.TimestampHeader, parsed.IsPresigned); hmacErr != nil {
				if auditLogger != nil {
					auditLogger(parsed.AccessKeyID, parsed.Timestamp, false, "missing_header")
				}
				reg.Counter("hmac_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleHMACError(w, r, hmacErr, errorHandler)
				return
			}

			if hmacErr := validateOptionalHeaders(r, optionalHeaders, parsed.Headers); hmacErr != nil {
				if auditLogger != nil {
					auditLogger(parsed.AccessKeyID, parsed.Timestamp, false, "unsigned_header")
				}
				reg.Counter("hmac_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleHMACError(w, r, hmacErr, errorHandler)
				return
			}

			if parsed.IsPresigned {
				if err := validatePresignedURLTimestamp(parsed.Timestamp, c.ClockSkewGrace); err != nil {
					if auditLogger != nil {
						auditLogger(parsed.AccessKeyID, parsed.Timestamp, false, "request_expired")
					}
					reg.Counter("hmac_auth_requests_total", "result").WithLabelValues("invalid").Inc()
					handleHMACError(w, r, errRequestExpired, errorHandler)
					return
				}
			} else {
				if err := validateTimestamp(parsed.Timestamp, c.MaxSkew, c.ClockSkewGrace); err != nil {
					if auditLogger != nil {
						auditLogger(parsed.AccessKeyID, parsed.Timestamp, false, "request_expired")
					}
					reg.Counter("hmac_auth_requests_total", "result").WithLabelValues("invalid").Inc()
					handleHMACError(w, r, errRequestExpired, errorHandler)
					return
				}
			}

			secretKeys := c.CredentialStore(parsed.AccessKeyID)
			// Filter secrets by minimum length based on algorithm
			// Short secrets can be brute-forced
			minLength := 32 // HMAC-SHA256 requires 32 bytes
			switch c.Algorithm {
			case SHA384:
				minLength = 48
			case SHA512:
				minLength = 64
			}
			var validSecretKeys []string
			for _, secret := range secretKeys {
				if len(secret) >= minLength {
					validSecretKeys = append(validSecretKeys, secret)
				}
			}
			if len(validSecretKeys) == 0 {
				if auditLogger != nil {
					auditLogger(parsed.AccessKeyID, parsed.Timestamp, false, "invalid_credentials")
				}
				reg.Counter("hmac_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleHMACError(w, r, errInvalidCredentials, errorHandler)
				return
			}
			secretKeys = validSecretKeys

			var bodyHash string
			if c.AllowUnsignedPayload {
				bodyHash = "UNSIGNED-PAYLOAD"
			} else {
				bodyHash, err = computeBodyHash(r, c.Algorithm, c.MaxBodySize)
				if err != nil {
					if auditLogger != nil {
						auditLogger(parsed.AccessKeyID, parsed.Timestamp, false, "body_too_large")
					}
					reg.Counter("hmac_auth_requests_total", "result").WithLabelValues("invalid").Inc()
					handleHMACError(w, r, &AuthError{
						Title:  "Request Body Too Large",
						Status: http.StatusRequestEntityTooLarge,
						Detail: "Request body exceeds maximum size for HMAC verification",
					}, errorHandler)
					return
				}
			}

			query := r.URL.Query()
			if parsed.IsPresigned {
				query.Del(QueryAlgorithm)
				query.Del(QueryCredential)
				query.Del(QuerySignedHeaders)
				query.Del(QuerySignature)
			}
			var credentialTimestamp time.Time
			if parsed.IsPresigned {
				credentialTimestamp = parsed.Timestamp
			}
			headers := canonicalHeaders(r, parsed.Headers, c.TimestampHeader, credentialTimestamp)
			credential := credentialString(parsed.AccessKeyID, parsed.Timestamp)
			canonicalRequest := buildCanonicalRequest(r, query, credential, headers, bodyHash)

			authenticated := false
			for _, secretKey := range secretKeys {
				expectedSig := computeHMACSignature(secretKey, canonicalRequest, c.Algorithm)
				if subtle.ConstantTimeCompare(parsed.Signature, expectedSig) == 1 {
					authenticated = true
					break
				}
			}

			if !authenticated {
				if auditLogger != nil {
					auditLogger(parsed.AccessKeyID, parsed.Timestamp, false, "signature_mismatch")
				}
				reg.Counter("hmac_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				handleHMACError(w, r, errSignatureMismatch, errorHandler)
				return
			}

			if auditLogger != nil {
				auditLogger(parsed.AccessKeyID, parsed.Timestamp, true, "")
			}
			reg.Counter("hmac_auth_requests_total", "result").WithLabelValues("valid").Inc()

			// Do not leak the presigned credentials and signature to handlers.
			if parsed.IsPresigned {
				r.URL.RawQuery = query.Encode()
			}

			ctx := context.WithValue(r.Context(), AccessKeyIDContextKey, parsed.AccessKeyID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// parseAuthorizationHeader parses the Authorization header
// Format: HMAC-<ALGORITHM> Credential=<access-key-id>/<timestamp>, SignedHeaders=<headers>, Signature=<base64>
func parseAuthorizationHeader(header, timestampHeader string) (*parsedAuth, error) {
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 {
		return nil, errors.New("invalid format: missing algorithm")
	}

	algo := parts[0]
	if !strings.HasPrefix(algo, "HMAC-") {
		return nil, errors.New("invalid format: not HMAC algorithm")
	}

	rest := parts[1]
	result := &parsedAuth{
		Algorithm: algo,
	}

	// Split by comma, but handle potential spaces
	pairs := splitAuthPairs(rest)

	for _, pair := range pairs {
		kv := strings.SplitN(pair, "=", 2)
		if len(kv) != 2 {
			continue
		}
		key := strings.TrimSpace(kv[0])
		value := strings.TrimSpace(kv[1])

		switch key {
		case "Credential":
			// Format: access-key-id/timestamp
			credParts := strings.SplitN(value, "/", 2)
			if len(credParts) != 2 {
				return nil, errors.New("invalid credential format")
			}
			result.AccessKeyID = credParts[0]
			ts, err := time.Parse(time.RFC3339, credParts[1])
			if err != nil {
				// Try other common formats
				ts, err = time.Parse("2006-01-02T15:04:05Z", credParts[1])
				if err != nil {
					return nil, errors.New("invalid timestamp format")
				}
			}
			result.Timestamp = ts
		case "SignedHeaders":
			result.Headers = strings.Split(value, ";")
		case "Signature":
			sig, err := base64.StdEncoding.DecodeString(value)
			if err != nil {
				return nil, errors.New("invalid signature encoding")
			}
			result.Signature = sig
		}
	}

	if result.AccessKeyID == "" || result.Signature == nil || len(result.Headers) == 0 {
		return nil, errors.New("missing required fields")
	}

	return result, nil
}

// parsePresignedURLParams parses HMAC authentication parameters from URL query string
// Format: X-HMAC-Algorithm=HMAC-SHA256, X-HMAC-Credential=<access-key-id>/<timestamp>,
// X-HMAC-SignedHeaders=<headers>, X-HMAC-Signature=<base64>
func parsePresignedURLParams(r *http.Request) (*parsedAuth, error) {
	q := r.URL.Query()

	algo := q.Get(QueryAlgorithm)
	if algo == "" {
		return nil, errors.New("missing algorithm parameter")
	}

	credential := q.Get(QueryCredential)
	if credential == "" {
		return nil, errors.New("missing credential parameter")
	}

	signedHeaders := q.Get(QuerySignedHeaders)
	if signedHeaders == "" {
		return nil, errors.New("missing signed headers parameter")
	}

	signature := q.Get(QuerySignature)
	if signature == "" {
		return nil, errors.New("missing signature parameter")
	}

	// Parse credential: access-key-id/timestamp
	credParts := strings.SplitN(credential, "/", 2)
	if len(credParts) != 2 {
		return nil, errors.New("invalid credential format")
	}

	accessKeyID := credParts[0]
	ts, err := time.Parse(time.RFC3339, credParts[1])
	if err != nil {
		// Try other common formats
		ts, err = time.Parse("2006-01-02T15:04:05Z", credParts[1])
		if err != nil {
			return nil, errors.New("invalid timestamp format")
		}
	}

	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return nil, errors.New("invalid signature encoding")
	}

	return &parsedAuth{
		Algorithm:   algo,
		AccessKeyID: accessKeyID,
		Timestamp:   ts,
		Headers:     strings.Split(signedHeaders, ";"),
		Signature:   sig,
		IsPresigned: true,
	}, nil
}

// splitAuthPairs splits authorization header value by comma while respecting potential complexity
func splitAuthPairs(s string) []string {
	var parts []string
	var current strings.Builder

	for _, ch := range s {
		switch ch {
		case ',':
			parts = append(parts, current.String())
			current.Reset()
		default:
			current.WriteRune(ch)
		}
	}

	if current.Len() > 0 {
		parts = append(parts, current.String())
	}

	return parts
}

// validatePresignedURLTimestamp checks if the presigned URL has expired
// For presigned URLs, the timestamp is the expiration time
func validatePresignedURLTimestamp(expiration time.Time, grace time.Duration) error {
	now := time.Now().UTC()
	// URL is valid if now is before expiration + grace
	if now.After(expiration.Add(grace)) {
		return errors.New("presigned URL has expired")
	}
	return nil
}

// validateTimestamp checks if the request timestamp is within the allowed skew window
func validateTimestamp(ts time.Time, maxSkew, grace time.Duration) error {
	now := time.Now().UTC()
	diff := now.Sub(ts)
	if diff < 0 {
		diff = -diff
	}

	allowedSkew := maxSkew + grace
	if diff > allowedSkew {
		return errors.New("timestamp outside valid window")
	}

	if ts.After(now.Add(grace)) {
		return errors.New("timestamp in future")
	}

	return nil
}

// computeBodyHash reads the body and computes its hash
// Returns an error if the body exceeds maxBodySize
func computeBodyHash(r *http.Request, algo HashAlgorithm, maxBodySize int64) (string, error) {
	var h hash.Hash
	switch algo {
	case SHA256:
		h = sha256.New()
	case SHA384:
		h = sha512.New384()
	case SHA512:
		h = sha512.New()
	default:
		h = sha256.New()
	}

	if r.Body != nil {
		// Limit body read to maxBodySize + 1 to detect overflow. When the
		// length is known, preallocate at most 64 KiB so a false
		// Content-Length cannot force a large allocation; larger bodies grow
		// as they are read.
		const maxBodyPrealloc = 64 << 10
		var buf bytes.Buffer
		if r.ContentLength > 0 && r.ContentLength <= maxBodySize {
			buf.Grow(int(min(r.ContentLength, maxBodyPrealloc)))
		}
		if _, err := io.Copy(&buf, io.LimitReader(r.Body, maxBodySize+1)); err != nil {
			return "", err
		}
		body := buf.Bytes()
		if int64(len(body)) > maxBodySize {
			return "", errors.New("request body too large")
		}

		h.Write(body)
		// Restore body for next handlers without copying it through a string.
		r.Body = io.NopCloser(bytes.NewReader(body))
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

// computeHMACSignature computes the HMAC signature
func computeHMACSignature(secretKey, canonicalRequest string, algo HashAlgorithm) []byte {
	var h hash.Hash
	switch algo {
	case SHA256:
		h = hmac.New(sha256.New, []byte(secretKey))
	case SHA384:
		h = hmac.New(sha512.New384, []byte(secretKey))
	case SHA512:
		h = hmac.New(sha512.New, []byte(secretKey))
	default:
		h = hmac.New(sha256.New, []byte(secretKey))
	}

	stringToSign := "HMAC-" + string(algo) + "\n" + canonicalRequest
	h.Write([]byte(stringToSign))
	return h.Sum(nil)
}

// handleHMACError sends an error response
func handleHMACError(w http.ResponseWriter, r *http.Request, hmacErr *AuthError, handler http.HandlerFunc) {
	// Store a copy so a custom handler cannot mutate the package-level error
	// values shared by every request.
	errCopy := *hmacErr
	ctx := context.WithValue(r.Context(), ErrorContextKey, &errCopy)
	r = r.WithContext(ctx)

	if handler != nil {
		handler(w, r)
		return
	}
	defaultHMACErrorHandler(w, r)
}

// defaultHMACErrorHandler is the default error handler
func defaultHMACErrorHandler(w http.ResponseWriter, r *http.Request) {
	hmacErr := GetError(r)
	if hmacErr == nil {
		hmacErr = errInvalidCredentials
	}

	detail := problem.NewDetail(hmacErr.Status, hmacErr.Detail)
	detail.Type = hmacErr.Type
	detail.Title = hmacErr.Title
	_ = detail.RenderAuto(w, r)
}
