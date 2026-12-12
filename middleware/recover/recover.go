package recover

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestid"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// New creates a recover middleware with the provided configuration that recovers from panics,
// logs the panic (and a backtrace), and returns HTTP 500 if possible.
// It prints a request ID if one is provided. The logger comes from
// [Config.Logger] and defaults to [slog.Default].
//
// Note: Handler errors are handled directly by the router without panic.
// This middleware only catches actual panics from unexpected errors or explicit panic() calls.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("recover.New", cfg); ok {
		c = user.WithDefaults()
	}

	if c.StackSize < 0 {
		panic("recover: StackSize must not be negative")
	}

	logger := c.Logger
	if logger == nil {
		logger = slog.Default()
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

					// Real panic - log as error with stack trace. The requestid
					// middleware's context value is authoritative; the header is
					// the fallback when that middleware is not installed.
					reqID := redactRequestID(requestid.Get(r.Context()))
					if reqID == "" {
						reqID = redactRequestID(r.Header.Get(c.RequestIDHeader))
					}
					if reqID == "" {
						reqID = fmt.Sprintf("recover-%d", time.Now().UnixNano())
					}

					attrs := []any{
						"panic", rvr,
						"request_id", reqID,
					}

					if zconfig.OrDefault(c.EnableStackTrace, true) {
						stack := make([]byte, c.StackSize)
						length := runtime.Stack(stack, false)
						attrs = append(attrs, "stack", string(stack[:length]))
					}

					logger.Error("Recovered from panic", attrs...)

					if !isUpgradeRequest(r) {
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

// isUpgradeRequest reports whether the request asks to switch protocols. The
// Connection header is a comma-separated, case-insensitive token list, so
// values such as "keep-alive, Upgrade" must still be recognized. A valid
// upgrade request also carries a non-empty Upgrade header.
func isUpgradeRequest(r *http.Request) bool {
	if r.Header.Get(httpx.HeaderUpgrade) == "" {
		return false
	}
	for token := range strings.SplitSeq(r.Header.Get(httpx.HeaderConnection), ",") {
		if strings.EqualFold(strings.TrimSpace(token), httpx.ConnectionUpgrade) {
			return true
		}
	}
	return false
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

const maxRequestIDLength = 128

// redactRequestID removes control characters and caps the length of a
// client-supplied request ID before it is written to a log. Request IDs are
// correlation identifiers, not credentials, but they must not be able to
// inject log content.
func redactRequestID(value string) string {
	var b strings.Builder
	b.Grow(min(len(value), maxRequestIDLength))
	for _, r := range value {
		if b.Len() >= maxRequestIDLength {
			break
		}
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
