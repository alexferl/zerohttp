package requestbodysize

import (
	"net/http"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
)

// New creates a request size limiting middleware with the provided configuration
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("requestbodysize.New", cfg); ok {
		c = user.WithDefaults()
	}

	// Validate MaxBytes - use default if invalid
	if c.MaxBytes <= 0 {
		c.MaxBytes = DefaultConfig().MaxBytes
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "RequestBodySize")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			// Wrap the response writer to detect 413 status
			lrw := &limitResponseWriter{
				ResponseWriter: rwutil.NewResponseWriter(w),
				reg:            reg,
			}

			r.Body = http.MaxBytesReader(lrw, r.Body, c.MaxBytes)
			next.ServeHTTP(lrw, r)
		})
	}
}

// limitResponseWriter wraps ResponseWriter to detect when MaxBytesReader triggers a 413.
//
// It embeds rwutil.ResponseWriter so that optional interfaces (Flusher,
// Hijacker, Pusher, io.ReaderFrom) and Unwrap keep working through this
// middleware. That is required by http.ResponseController, streaming, and
// WebSocket upgrades.
type limitResponseWriter struct {
	*rwutil.ResponseWriter
	reg   metrics.Registry
	wrote bool
}

var (
	_ http.ResponseWriter = (*limitResponseWriter)(nil)
	_ http.Flusher        = (*limitResponseWriter)(nil)
	_ http.Hijacker       = (*limitResponseWriter)(nil)
	_ http.Pusher         = (*limitResponseWriter)(nil)
	_ interface {
		Unwrap() http.ResponseWriter
	} = (*limitResponseWriter)(nil)
)

func (lrw *limitResponseWriter) WriteHeader(code int) {
	if !lrw.wrote {
		lrw.wrote = true
		if code == http.StatusRequestEntityTooLarge {
			lrw.reg.Counter("request_body_size_rejected_total").Inc()
		}
	}
	lrw.ResponseWriter.WriteHeader(code)
}

func (lrw *limitResponseWriter) Write(p []byte) (int, error) {
	if !lrw.wrote {
		lrw.WriteHeader(http.StatusOK)
	}
	return lrw.ResponseWriter.Write(p)
}
