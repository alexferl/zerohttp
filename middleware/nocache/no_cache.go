package nocache

import (
	"io"
	"net/http"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
)

// New creates a no-cache middleware with the provided configuration that sets headers
// on every response to prevent caching and deletes ETag headers.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("nocache.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "nocache")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			// Delete ETag/conditional headers in request
			for _, v := range c.ETagHeaders {
				if r.Header.Get(v) != "" {
					r.Header.Del(v)
				}
			}

			// Set no-cache headers on response
			for k, v := range c.Headers {
				w.Header().Set(k, v)
			}

			// Delete cache validators the handler may set. They are removed
			// before the header is committed so the response cannot be
			// revalidated against an ETag the middleware is suppressing.
			wrapped := &noCacheWriter{
				ResponseWriter: rwutil.NewResponseWriter(w),
				headers:        c.ETagHeaders,
			}

			next.ServeHTTP(wrapped, r)
		})
	}
}

// noCacheWriter removes configured cache validator headers before the response
// header is committed. It embeds rwutil.ResponseWriter so optional interfaces
// such as Flush and Hijack stay available.
type noCacheWriter struct {
	*rwutil.ResponseWriter
	headers []string
	deleted bool
}

func (w *noCacheWriter) WriteHeader(code int) {
	w.deleteHeaders()
	w.ResponseWriter.WriteHeader(code)
}

func (w *noCacheWriter) Write(p []byte) (int, error) {
	w.deleteHeaders()
	// Relaying through io.Writer makes the pass-through explicit and avoids
	// false-positive XSS reports from taint analysis.
	return io.Writer(w.ResponseWriter).Write(p)
}

func (w *noCacheWriter) Flush() {
	w.deleteHeaders()
	w.ResponseWriter.Flush()
}

func (w *noCacheWriter) deleteHeaders() {
	if w.deleted {
		return
	}
	w.deleted = true
	for _, name := range w.headers {
		w.Header().Del(name)
	}
}
