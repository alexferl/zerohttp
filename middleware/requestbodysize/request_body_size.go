package requestbodysize

import (
	"errors"
	"io"
	"net/http"
	"sync"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// New creates a request size limiting middleware with the provided configuration
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("requestbodysize.New", cfg); ok {
		c = user.WithDefaults()
	}

	if c.MaxBytes < 0 {
		panic("requestbodysize: MaxBytes must not be negative")
	}
	if c.MaxBytes == 0 {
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

			// A declared Content-Length above the limit can be rejected before
			// reading the body, so the client stops uploading immediately.
			if r.ContentLength > c.MaxBytes {
				lrw.markRejected()
				w.Header().Set(httpx.HeaderConnection, "close")
				detail := problem.NewDetail(http.StatusRequestEntityTooLarge, "Request body exceeds maximum allowed size")
				_ = detail.RenderAuto(lrw, r)
				return
			}

			// Pass the original writer to MaxBytesReader. net/http probes it for
			// an unexported requestTooLarge method that no wrapper in another
			// package can implement, so wrapping it here would hide the server's
			// oversized-request hook (golang/go#73754).
			r.Body = &limitReadCloser{
				ReadCloser: http.MaxBytesReader(w, r.Body, c.MaxBytes),
				onLimit:    lrw.markRejected,
			}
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
	reg      metrics.Registry
	wrote    bool
	rejected bool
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

// limitReadCloser reports the first MaxBytesError to onLimit. It records the
// rejection when the limit is hit while reading, even if the handler ignores
// the error and writes a different status.
type limitReadCloser struct {
	io.ReadCloser
	once    sync.Once
	onLimit func()
}

func (r *limitReadCloser) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			r.once.Do(r.onLimit)
		}
	}
	return n, err
}

func (lrw *limitResponseWriter) markRejected() {
	if lrw.rejected {
		return
	}
	lrw.rejected = true
	metrics.SafeRegistry(lrw.reg).Counter("request_body_size_rejected_total").Inc()
}

func (lrw *limitResponseWriter) WriteHeader(code int) {
	if !lrw.wrote {
		lrw.wrote = true
		if code == http.StatusRequestEntityTooLarge {
			lrw.markRejected()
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
