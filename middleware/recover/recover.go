package recover

import (
	"fmt"
	"net/http"
	"runtime"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	zconfig "github.com/alexferl/zerohttp/internal/config"
	"github.com/alexferl/zerohttp/internal/problem"
	"github.com/alexferl/zerohttp/internal/rwutil"
	"github.com/alexferl/zerohttp/log"
	"github.com/alexferl/zerohttp/metrics"
)

// New creates a recover middleware with the provided configuration that recovers from panics,
// logs the panic (and a backtrace), and returns HTTP 500 if possible.
// It prints a request ID if one is provided.
//
// Note: Handler errors are handled directly by the router without panic.
// This middleware only catches actual panics from unexpected errors or explicit panic() calls.
func New(logger log.Logger, cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig
	if len(cfg) > 0 {
		zconfig.Merge(&c, cfg[0])
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rw := &recoverResponseWriter{
				ResponseWriter: rwutil.NewResponseWriter(w),
			}

			defer func() {
				if rvr := recover(); rvr != nil {
					if rvr == http.ErrAbortHandler {
						panic(rvr)
					}

					metrics.SafeRegistry(metrics.GetRegistry(r.Context())).Counter("recover_panics_total").Inc()

					// Real panic - log as error with stack trace
					reqID := r.Header.Get(c.RequestIDHeader)
					if reqID == "" {
						reqID = fmt.Sprintf("recover-%d", time.Now().UnixNano())
					}

					fields := []log.Field{
						log.P(rvr),
						log.F("request_id", reqID),
					}

					if zconfig.OrDefault(c.EnableStackTrace, true) {
						stack := make([]byte, c.StackSize)
						length := runtime.Stack(stack, false)
						fields = append(fields, log.F("stack", string(stack[:length])))
					}

					logger.Error("Recovered from panic", fields...)

					if r.Header.Get(httpx.HeaderConnection) != httpx.ConnectionUpgrade {
						// A committed response cannot be replaced: appending a
						// 500 body would corrupt the response stream, and the
						// headers have already been sent.
						if rw.HeaderWritten() || rw.flushed {
							return
						}
						clearFramingHeaders(rw.Header())
						detail := problem.NewDetail(http.StatusInternalServerError, "Internal server error")
						_ = detail.RenderAuto(rw, r)
					}
				}
			}()
			next.ServeHTTP(rw, r)
		})
	}
}

// recoverResponseWriter tracks a flush, which commits the response even when
// no body has been written. It embeds rwutil.ResponseWriter, which tracks final
// header and body writes and preserves the optional interfaces.
type recoverResponseWriter struct {
	*rwutil.ResponseWriter
	flushed bool
}

func (rw *recoverResponseWriter) Flush() {
	rw.flushed = true
	rw.ResponseWriter.Flush()
}

// clearFramingHeaders removes headers that describe the body the handler was
// going to write so the replacement error response is framed by the server.
func clearFramingHeaders(h http.Header) {
	h.Del(httpx.HeaderContentLength)
	h.Del(httpx.HeaderTransferEncoding)
	h.Del(httpx.HeaderTrailer)
}
