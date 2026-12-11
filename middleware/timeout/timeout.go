package timeout

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/problem"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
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
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("timeout.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "Timeout")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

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
			panicChan := make(chan any, 1)

			tw := &timeoutWriter{
				w:     w,
				h:     make(http.Header),
				req:   r,
				timer: timer,
			}

			go func() {
				defer func() {
					if p := recover(); p != nil {
						panicChan <- p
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

				tw.writeHeaderToUnderlyingLocked()
				_, _ = w.Write(tw.wbuf.Bytes()) // Best effort write
			case <-ctx.Done():
				tw.mu.Lock()
				defer tw.mu.Unlock()

				if tw.hijacked {
					return
				}

				if timedOut.Load() {
					metrics.SafeRegistry(metrics.GetRegistry(r.Context())).Counter("timeout_requests_total").Inc()

					detail := problem.NewDetail(c.StatusCode, c.Message)
					_ = detail.RenderAuto(w, r) // Best effort - client may have disconnected
					tw.err = ErrTimeoutWrite
				}
			}
		})
	}
}

type timeoutWriter struct {
	w     http.ResponseWriter
	h     http.Header
	wbuf  bytes.Buffer
	req   *http.Request
	timer *time.Timer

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

	return tw.wbuf.Write(p)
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

	// Flush buffered content to underlying writer
	tw.writeHeaderToUnderlyingLocked()
	if tw.wbuf.Len() > 0 {
		_, _ = tw.w.Write(tw.wbuf.Bytes())
		tw.wbuf.Reset()
	}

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
		tw.writeHeaderToUnderlyingLocked()
		if tw.wbuf.Len() > 0 {
			_, _ = tw.w.Write(tw.wbuf.Bytes())
			tw.wbuf.Reset()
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
