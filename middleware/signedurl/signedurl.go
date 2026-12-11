package signedurl

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/problem"
	"go.zerohttp.dev/zerohttp/v2/metrics"
)

const (
	payloadVersion = "v1"
	minSecretLen   = 32
)

var (
	// ErrMissing is returned when the expiry or signature parameter is absent.
	ErrMissing = errors.New("signedurl: missing expiry or signature")
	// ErrExpired is returned when the URL has expired.
	ErrExpired = errors.New("signedurl: expired")
	// ErrInvalid is returned when the signature does not match.
	ErrInvalid = errors.New("signedurl: invalid signature")
)

// Signer generates and verifies HMAC-signed URLs. One Signer can both sign
// URLs and validate requests through [Signer.Middleware].
type Signer struct {
	secrets      map[string][]byte
	rotation     bool
	activeKeyID  string
	kidParam     string
	sigParam     string
	expParam     string
	bindHost     bool
	leeway       time.Duration
	now          func() time.Time
	errorHandler func(http.ResponseWriter, *http.Request, error)
}

// New creates signed URL validation middleware.
//
// Every request must carry a valid expiry and signature. Requests that fail
// validation receive 403 Forbidden with a Problem Details response. On success
// the expiry and signature parameters are removed before the handler runs, so
// they do not reach caches or upstream services.
func New(cfg ...Config) func(http.Handler) http.Handler {
	return NewSigner(cfg...).Middleware()
}

// NewSigner creates a Signer for generating and verifying URLs.
//
// It panics when neither Secret nor Secrets is set, when both are set, when
// any secret is shorter than 32 bytes, or when Secrets is set without a valid
// ActiveKeyID.
func NewSigner(cfg ...Config) *Signer {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("signedurl.NewSigner", cfg); ok {
		c = user.withDefaults()
	}
	c = normalizeConfig(c)

	rotation := len(c.Secrets) > 0
	if rotation && len(c.Secret) > 0 {
		panic("signedurl: Secret and Secrets are mutually exclusive")
	}
	if !rotation && len(c.Secret) == 0 {
		panic("signedurl: Secret or Secrets is required")
	}

	secrets := map[string][]byte{"": c.Secret}
	if rotation {
		secrets = maps.Clone(c.Secrets)
		if c.ActiveKeyID == "" {
			panic("signedurl: ActiveKeyID is required when Secrets is set")
		}
		if _, ok := secrets[c.ActiveKeyID]; !ok {
			panic("signedurl: ActiveKeyID not found in Secrets")
		}
	} else {
		c.ActiveKeyID = ""
	}

	for id, secret := range secrets {
		if len(secret) < minSecretLen {
			if id == "" {
				panic("signedurl: Secret must be at least 32 bytes")
			}
			panic("signedurl: secret for key " + id + " must be at least 32 bytes")
		}
	}

	return &Signer{
		secrets:      secrets,
		rotation:     rotation,
		activeKeyID:  c.ActiveKeyID,
		kidParam:     c.KeyIDParam,
		sigParam:     c.SignatureParam,
		expParam:     c.ExpiresParam,
		bindHost:     c.BindHost != nil && *c.BindHost,
		leeway:       c.Leeway,
		now:          c.Now,
		errorHandler: c.ErrorHandler,
	}
}

// Middleware returns the signed URL validation middleware for s.
func (s *Signer) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			params, err := url.ParseQuery(r.URL.RawQuery)
			if err == nil {
				err = s.verifyParams(params, r.URL.EscapedPath(), r.Method, r.Host, s.now())
			}
			if err != nil {
				metrics.SafeRegistry(metrics.GetRegistry(r.Context())).
					Counter("signedurl_rejected_total", "reason").
					WithLabelValues(rejectReason(err)).
					Inc()
				s.handleError(w, r, err)
				return
			}

			params.Del(s.sigParam)
			params.Del(s.expParam)
			if s.rotation {
				params.Del(s.kidParam)
			}
			r.URL.RawQuery = params.Encode()

			next.ServeHTTP(w, r)
		})
	}
}

// Sign returns rawURL with the expiry and signature query parameters added.
// The signature covers the method, the host (unless BindHost is disabled),
// the path, the remaining query parameters, the expiry, and the key ID when
// key rotation is enabled.
//
// rawURL must be absolute so the host can be bound to the signature.
func (s *Signer) Sign(rawURL, method string, expires time.Time) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	if u.Scheme == "" || u.Host == "" {
		return "", errors.New("signedurl: URL must be absolute")
	}

	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		return "", errors.New("signedurl: method is required")
	}

	kid := s.activeKeyID
	secret := s.secrets[kid]
	exp := strconv.FormatInt(expires.Unix(), 10)
	params, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", err
	}
	signature := s.compute(secret, s.payload(params, method, u.Host, u.EscapedPath(), exp, kid))

	params.Set(s.expParam, exp)
	params.Set(s.sigParam, signature)
	if s.rotation {
		params.Set(s.kidParam, kid)
	}
	u.RawQuery = params.Encode()

	return u.String(), nil
}

// Verify checks that rawURL carries a valid signature for method at now.
// The host of rawURL is used when BindHost is enabled.
func (s *Signer) Verify(rawURL, method string, now time.Time) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ErrInvalid
	}
	params, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return ErrInvalid
	}
	return s.verifyParams(params, u.EscapedPath(), method, u.Host, now)
}

func (s *Signer) verifyParams(params url.Values, path, method, host string, now time.Time) error {
	expValue := params.Get(s.expParam)
	signature := params.Get(s.sigParam)
	if expValue == "" || signature == "" {
		return ErrMissing
	}

	expires, err := strconv.ParseInt(expValue, 10, 64)
	if err != nil {
		return ErrInvalid
	}
	if now.After(time.Unix(expires, 0).Add(s.leeway)) {
		return ErrExpired
	}

	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		return ErrInvalid
	}

	kid := ""
	if s.rotation {
		kid = params.Get(s.kidParam)
		if kid == "" {
			return ErrInvalid
		}
	}
	secret, ok := s.secrets[kid]
	if !ok {
		return ErrInvalid
	}

	expected := s.compute(secret, s.payload(params, method, host, path, expValue, kid))
	if !hmac.Equal([]byte(expected), []byte(signature)) {
		return ErrInvalid
	}
	return nil
}

// payload is the canonical string that is signed. Query parameters are sorted
// by url.Values.Encode, so parameter order does not matter.
func (s *Signer) payload(params url.Values, method, host, path, exp, kid string) string {
	params.Del(s.sigParam)
	params.Del(s.expParam)
	if s.rotation {
		params.Del(s.kidParam)
	}

	boundHost := ""
	if s.bindHost {
		boundHost = normalizeHost(host)
	}

	if path == "" {
		path = "/"
	}

	return payloadVersion + "\n" + method + "\n" + boundHost + "\n" + path + "\n" + params.Encode() + "\n" + exp + "\n" + kid
}

// normalizeHost lowercases the host, drops a trailing dot, and removes the
// default ports 80 and 443 so a URL signed for example.com matches a request
// whose Host is example.com:443 or example.com:80.
func normalizeHost(host string) string {
	host = strings.ToLower(host)
	switch {
	case strings.HasSuffix(host, ":80"):
		host = strings.TrimSuffix(host, ":80")
	case strings.HasSuffix(host, ":443"):
		host = strings.TrimSuffix(host, ":443")
	}
	return strings.TrimSuffix(host, ".")
}

func (s *Signer) compute(secret []byte, payload string) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func rejectReason(err error) string {
	switch {
	case errors.Is(err, ErrMissing):
		return "missing"
	case errors.Is(err, ErrExpired):
		return "expired"
	default:
		return "invalid"
	}
}

func (s *Signer) handleError(w http.ResponseWriter, r *http.Request, err error) {
	if s.errorHandler != nil {
		s.errorHandler(w, r, err)
		return
	}
	_ = problem.NewDetail(http.StatusForbidden, "invalid or expired signature").RenderAuto(w, r)
}
