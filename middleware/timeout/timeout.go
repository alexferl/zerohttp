package timeout

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// ErrTimeoutWrite is returned when the timeout middleware fails to write response data.
var ErrTimeoutWrite = errors.New("zerohttp: timeout middleware write failed")

// New creates a timeout middleware with the provided configuration that enforces request timeouts by canceling the context
// after a specified duration. When the timeout is exceeded, it returns an HTTP 504
// Gateway Timeout response to the client.
//
// Important: Your handler must monitor the ctx.Done() channel to detect when the
// context deadline has been reached. If you don't check this channel and return
// appropriately, the timeout mechanism will be ineffective and the request will
// continue processing beyond the intended timeout period.
//
// Response data is buffered up to Config.MaxBufferSize so a timeout can still
// replace the response with the configured status. Once the buffer overflows or
// the handler flushes, the response is committed and a later timeout cannot
// append another response.
//
// New panics when Duration is not positive or StatusCode is outside the
// 400-599 range.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("timeout.New", cfg); ok {
		c = user.withDefaults()
	}
	validateConfig(c)
	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "Timeout")

	logger := c.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			// Use a stoppable timer rather than context.WithTimeout so a
			// successful Hijack can end the request deadline without canceling
			// the handler's context.
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			var timedOut atomic.Bool
			timer := time.AfterFunc(c.Duration, func() {
				timedOut.Store(true)
				cancel()
			})
			defer timer.Stop()

			done := make(chan struct{})
			panicChan := make(chan any)
			stop := make(chan struct{})
			defer close(stop)

			tw := &timeoutWriter{
				w:             w,
				h:             make(http.Header),
				req:           r,
				timer:         timer,
				maxBufferSize: c.MaxBufferSize,
			}

			go func() {
				defer func() {
					if p := recover(); p != nil {
						select {
						case panicChan <- p:
						case <-stop:
							// The middleware already returned, so there is no
							// caller left to re-panic to. Report the panic
							// instead of silently swallowing it.
							if p != http.ErrAbortHandler {
								logger.Error("timeout: handler panicked after the timeout response",
									"panic", p,
									"method", r.Method,
									"path", r.URL.Path,
								)
							}
						}
					}
				}()
				next.ServeHTTP(tw, r.WithContext(ctx))
				close(done)
			}()

			select {
			case p := <-panicChan:
				panic(p)
			case <-done:
				tw.mu.Lock()
				defer tw.mu.Unlock()

				if tw.hijacked {
					return
				}

				// A handler that gave up because of the deadline without
				// producing a response must not turn into an empty 200.
				if timedOut.Load() && !tw.hasResponseLocked() {
					tw.err = ErrTimeoutWrite
					reg.Counter("timeout_requests_total").Inc()
					renderTimeout(w, r, c)
					return
				}

				tw.flushBufferedLocked()
			case <-ctx.Done():
				tw.mu.Lock()
				defer tw.mu.Unlock()

				if tw.hijacked {
					return
				}

				tw.err = ErrTimeoutWrite

				// If the handler completed at the same moment as the deadline,
				// prefer its response over the timeout.
				select {
				case <-done:
					if tw.hasResponseLocked() {
						tw.flushBufferedLocked()
						return
					}
				default:
				}

				if !timedOut.Load() {
					// The caller canceled the request. The handler may still be
					// running, but its writes now fail fast.
					return
				}

				reg.Counter("timeout_requests_total").Inc()

				// A response that already reached the client cannot be
				// replaced, and appending a 504 would corrupt the stream.
				if tw.wroteUnderlying {
					return
				}

				renderTimeout(w, r, c)
			}
		})
	}
}

func renderTimeout(w http.ResponseWriter, r *http.Request, c Config) {
	_ = problem.NewDetail(c.StatusCode, c.Message).RenderAuto(w, r) // Best effort - client may have disconnected
}

type timeoutWriter struct {
	w             http.ResponseWriter
	h             http.Header
	wbuf          bytes.Buffer
	req           *http.Request
	timer         *time.Timer
	maxBufferSize int64

	mu              sync.Mutex
	err             error
	wroteHeader     bool
	wroteUnderlying bool
	hijacked        bool
	code            int
}

var (
	_ http.ResponseWriter                       = (*timeoutWriter)(nil)
	_ http.Flusher                              = (*timeoutWriter)(nil)
	_ http.Hijacker                             = (*timeoutWriter)(nil)
	_ http.Pusher                               = (*timeoutWriter)(nil)
	_ io.ReaderFrom                             = (*timeoutWriter)(nil)
	_ interface{ Unwrap() http.ResponseWriter } = (*timeoutWriter)(nil)
)

func (tw *timeoutWriter) Header() http.Header {
	return tw.h
}

func (tw *timeoutWriter) Write(p []byte) (int, error) {
	tw.mu.Lock()
	defer tw.mu.Unlock()

	if tw.err != nil {
		return 0, tw.err
	}

	if !tw.wroteHeader {
		tw.writeHeaderLocked(http.StatusOK)
	}

	// Once the response is committed, buffer no more: a timeout can no longer
	// replace it, and direct writes keep memory bounded.
	if tw.wroteUnderlying {
		return tw.writeThroughLocked(p)
	}

	if tw.maxBufferSize <= 0 {
		return tw.wbuf.Write(p)
	}

	total := 0
	for len(p) > 0 {
		if tw.wroteUnderlying {
			n, err := tw.writeThroughLocked(p)
			return total + n, err
		}

		remaining := tw.maxBufferSize - int64(tw.wbuf.Len())
		if remaining <= 0 {
			tw.flushBufferedLocked()
			if tw.err != nil {
				return total, tw.err
			}
			continue
		}

		chunk := p
		if int64(len(chunk)) > remaining {
			chunk = chunk[:remaining]
		}

		n, err := tw.wbuf.Write(chunk)
		total += n
		p = p[n:]
		if err != nil {
			return total, err
		}
		if int64(tw.wbuf.Len()) >= tw.maxBufferSize {
			tw.flushBufferedLocked()
			if tw.err != nil {
				return total, tw.err
			}
		}
	}

	return total, nil
}

// writeThroughLocked copies p through the buffer in bounded chunks and writes
// it to the wrapped writer. The buffer is the single write path, so response
// bytes are not handed to the underlying writer directly. The caller must hold
// tw.mu.
func (tw *timeoutWriter) writeThroughLocked(p []byte) (int, error) {
	const chunkSize = 32 * 1024

	total := 0
	for len(p) > 0 {
		chunk := p
		if len(chunk) > chunkSize {
			chunk = chunk[:chunkSize]
		}

		_, _ = tw.wbuf.Write(chunk)
		n, err := tw.w.Write(tw.wbuf.Bytes())
		tw.wbuf.Reset()
		total += n
		if err != nil {
			return total, err
		}
		if n != len(chunk) {
			return total, io.ErrShortWrite
		}
		p = p[len(chunk):]
	}
	return total, nil
}

// flushBufferedLocked commits the status and headers and writes any buffered
// body data to the wrapped writer. The caller must hold tw.mu.
func (tw *timeoutWriter) flushBufferedLocked() {
	tw.writeHeaderToUnderlyingLocked()
	if tw.wbuf.Len() == 0 {
		return
	}
	_, err := tw.w.Write(tw.wbuf.Bytes())
	tw.wbuf.Reset()
	if err != nil {
		tw.err = err
	}
}

// hasResponseLocked reports whether the handler produced any part of a
// response. The caller must hold tw.mu.
func (tw *timeoutWriter) hasResponseLocked() bool {
	return tw.wroteUnderlying || tw.wroteHeader || tw.wbuf.Len() > 0
}

func (tw *timeoutWriter) WriteHeader(code int) {
	tw.mu.Lock()
	defer tw.mu.Unlock()

	if rwutil.IsInformational(code) {
		tw.writeInformationalLocked(code)
		return
	}
	tw.writeHeaderLocked(code)
}

// writeInformationalLocked forwards a 1xx response immediately. Informational
// responses never commit the final status; per RFC 8297 their headers stay in
// the map and are sent again with the final response.
func (tw *timeoutWriter) writeInformationalLocked(code int) {
	if tw.err != nil || tw.wroteHeader || tw.wroteUnderlying || tw.hijacked {
		return
	}
	maps.Copy(tw.w.Header(), tw.h)
	tw.w.WriteHeader(code)
}

func (tw *timeoutWriter) writeHeaderLocked(code int) {
	if tw.err != nil {
		return
	}

	if tw.wroteHeader {
		return
	}

	tw.wroteHeader = true
	tw.code = code
}

// writeHeaderToUnderlyingLocked commits the status line and headers to the
// wrapped writer exactly once, so later flushes or the final write do not
// emit a superfluous WriteHeader call.
func (tw *timeoutWriter) writeHeaderToUnderlyingLocked() {
	if tw.wroteUnderlying {
		return
	}
	if !tw.wroteHeader {
		tw.wroteHeader = true
		tw.code = http.StatusOK
	}
	// The handler sets headers on tw.h; commit them before the status line.
	maps.Copy(tw.w.Header(), tw.h)
	tw.w.WriteHeader(tw.code)
	tw.wroteUnderlying = true
}

// Flush implements http.Flusher. Flushes buffered content to the underlying writer.
func (tw *timeoutWriter) Flush() {
	tw.mu.Lock()
	defer tw.mu.Unlock()

	if tw.err != nil || tw.hijacked {
		return
	}

	tw.flushBufferedLocked()
	if f, ok := tw.w.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap returns the underlying ResponseWriter for http.ResponseController.
func (tw *timeoutWriter) Unwrap() http.ResponseWriter {
	return tw.w
}

// Hijack flushes the buffered response and hands the connection to the
// handler. Timeout enforcement stops after a successful hijack.
func (tw *timeoutWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	tw.mu.Lock()
	defer tw.mu.Unlock()

	if tw.err != nil {
		return nil, nil, tw.err
	}
	hj, ok := tw.w.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("timeout: underlying ResponseWriter does not support hijacking")
	}

	// Commit a response the handler already produced. A bare hijack, such as
	// a WebSocket upgrade, must not get a status line written before the
	// handler sends its own handshake.
	if tw.wroteHeader || tw.wbuf.Len() > 0 {
		tw.flushBufferedLocked()
		if tw.err != nil {
			return nil, nil, tw.err
		}
	}

	conn, rw, err := hj.Hijack()
	if err != nil {
		return nil, nil, err
	}
	if tw.timer != nil {
		tw.timer.Stop()
	}
	tw.hijacked = true
	tw.err = ErrTimeoutWrite
	return conn, rw, nil
}

// Push implements http.Pusher.
func (tw *timeoutWriter) Push(target string, opts *http.PushOptions) error {
	if ps, ok := tw.w.(http.Pusher); ok {
		return ps.Push(target, opts)
	}
	return errors.New("timeout: underlying ResponseWriter does not support push")
}

// ReadFrom implements io.ReaderFrom through the buffered writer.
func (tw *timeoutWriter) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{tw}, r)
}
