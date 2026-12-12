package basicauth

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

var (
	// ErrMissingCredentials is set when the request does not carry Basic
	// credentials.
	ErrMissingCredentials = errors.New("missing credentials")

	// ErrInvalidCredentials is set when the presented credentials are not
	// accepted.
	ErrInvalidCredentials = errors.New("invalid credentials")
)

type (
	identityContextKey struct{}
	errorContextKey    struct{}
)

// IdentityContextKey holds the authenticated username on the request context.
var IdentityContextKey = identityContextKey{}

// ErrorContextKey holds the authentication error on the request context.
var ErrorContextKey = errorContextKey{}

// GetIdentity retrieves the authenticated username from the request.
func GetIdentity(r *http.Request) (string, bool) {
	username, ok := r.Context().Value(IdentityContextKey).(string)
	return username, ok
}

// GetError retrieves the authentication error from the request.
func GetError(r *http.Request) error {
	err, _ := r.Context().Value(ErrorContextKey).(error)
	return err
}

// New creates a basic authentication middleware with the provided configuration
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("basicauth.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "basicauth")

	// Escape the realm once so a configured value cannot break out of the
	// quoted string in the challenge.
	realm := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(c.Realm)
	errorHandler := c.ErrorHandler
	if errorHandler == nil {
		errorHandler = defaultErrorHandler
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			user, pass, ok := r.BasicAuth()
			if !ok {
				reg.Counter("basic_auth_requests_total", "result").WithLabelValues("missing").Inc()
				basicAuthFailed(w, r, realm, errorHandler, ErrMissingCredentials)
				return
			}

			var isValid bool

			if c.Validator != nil {
				isValid = c.Validator(user, pass)
			} else if c.Credentials != nil {
				credPass, credUserOk := c.Credentials[user]
				isValid = credUserOk && subtle.ConstantTimeCompare([]byte(pass), []byte(credPass)) == 1
			} else {
				isValid = false
			}

			if !isValid {
				reg.Counter("basic_auth_requests_total", "result").WithLabelValues("invalid").Inc()
				basicAuthFailed(w, r, realm, errorHandler, ErrInvalidCredentials)
				return
			}

			reg.Counter("basic_auth_requests_total", "result").WithLabelValues("valid").Inc()

			ctx := context.WithValue(r.Context(), IdentityContextKey, user)
			r = r.WithContext(ctx)
			if c.OnSuccess != nil {
				c.OnSuccess(r, user)
			}
			next.ServeHTTP(w, r)
		})
	}
}

// basicAuthFailed sends the RFC 7617 challenge and hands the failure to the
// configured error handler. The challenge is set first so a custom handler
// cannot accidentally omit it.
func basicAuthFailed(w http.ResponseWriter, r *http.Request, realm string, errorHandler http.HandlerFunc, err error) {
	// Set replaces a challenge from an outer middleware instead of appending a
	// second value.
	w.Header().Set(httpx.HeaderWWWAuthenticate, `Basic realm="`+realm+`"`)

	ctx := context.WithValue(r.Context(), ErrorContextKey, err)
	errorHandler(w, r.WithContext(ctx))
}

func defaultErrorHandler(w http.ResponseWriter, r *http.Request) {
	_ = problem.NewDetail(http.StatusUnauthorized, "Authentication required").RenderAuto(w, r)
}
