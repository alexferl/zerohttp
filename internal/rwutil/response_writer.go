package rwutil

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
)

// ResponseWriter wraps http.ResponseWriter to capture status code and
// track whether the header has been written. This is a reusable component
// used by multiple middlewares instead of duplicating the same code.
type ResponseWriter struct {
	http.ResponseWriter
	statusCode    int
	headerWritten bool
	flushed       bool
	hijacked      bool
}

// NewResponseWriter creates a new ResponseWriter with default status code 200.
func NewResponseWriter(w http.ResponseWriter) *ResponseWriter {
	return &ResponseWriter{
		ResponseWriter: w,
		statusCode:     http.StatusOK,
	}
}

// IsInformational reports whether code is a 1xx informational status other
// than 101 Switching Protocols. Informational responses are sent immediately
// and do not commit the final response.
func IsInformational(code int) bool {
	return code >= 100 && code <= 199 && code != http.StatusSwitchingProtocols
}

// WriteHeader captures the status code and forwards to the underlying ResponseWriter.
// It ensures the header is only written once. Informational responses are
// forwarded immediately and do not commit the final response.
func (rw *ResponseWriter) WriteHeader(code int) {
	if IsInformational(code) {
		rw.ResponseWriter.WriteHeader(code)
		return
	}
	if rw.headerWritten {
		return // Prevent multiple WriteHeader calls
	}
	rw.statusCode = code
	rw.headerWritten = true
	// WriteHeader does not return an error per http.ResponseWriter interface.
	// Once headers are written, the connection is committed and errors cannot
	// be handled meaningfully at this layer.
	rw.ResponseWriter.WriteHeader(code)
}

// Write writes the data to the connection, writing the header first if needed.
func (rw *ResponseWriter) Write(data []byte) (int, error) {
	if !rw.headerWritten {
		rw.WriteHeader(http.StatusOK)
	}
	return rw.ResponseWriter.Write(data)
}

// StatusCode returns the captured status code.
// If WriteHeader was never called, it returns the default 200.
func (rw *ResponseWriter) StatusCode() int {
	return rw.statusCode
}

// HeaderWritten returns true if WriteHeader has been called.
func (rw *ResponseWriter) HeaderWritten() bool {
	return rw.headerWritten
}

// Committed reports whether the response has started. It is true after a
// final status or body write, a flush, or a successful hijack.
func (rw *ResponseWriter) Committed() bool {
	return rw.headerWritten || rw.flushed || rw.hijacked
}

// Flush implements http.Flusher to support streaming responses like SSE.
// If the underlying ResponseWriter does not support flushing, this is a no-op.
func (rw *ResponseWriter) Flush() {
	rw.flushed = true
	if f, ok := rw.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap returns the underlying ResponseWriter. It allows
// http.ResponseController to reach optional interfaces such as Hijack,
// SetReadDeadline, and EnableFullDuplex.
func (rw *ResponseWriter) Unwrap() http.ResponseWriter {
	return rw.ResponseWriter
}

// Hijack implements http.Hijacker. It returns an error when the underlying
// ResponseWriter does not support hijacking.
func (rw *ResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := rw.ResponseWriter.(http.Hijacker); ok {
		conn, rw2, err := hj.Hijack()
		if err == nil {
			rw.hijacked = true
		}
		return conn, rw2, err
	}
	return nil, nil, errors.New("rwutil: underlying ResponseWriter does not support hijacking")
}

// Push implements http.Pusher. It returns an error when the underlying
// ResponseWriter does not support server push.
func (rw *ResponseWriter) Push(target string, opts *http.PushOptions) error {
	if ps, ok := rw.ResponseWriter.(http.Pusher); ok {
		return ps.Push(target, opts)
	}
	return errors.New("rwutil: underlying ResponseWriter does not support push")
}

// ReadFrom implements io.ReaderFrom. It forwards to the underlying writer
// when it supports ReaderFrom, otherwise it copies through Write.
func (rw *ResponseWriter) ReadFrom(r io.Reader) (int64, error) {
	if !rw.headerWritten {
		rw.WriteHeader(http.StatusOK)
	}
	if rf, ok := rw.ResponseWriter.(io.ReaderFrom); ok {
		return rf.ReadFrom(r)
	}
	return io.Copy(struct{ io.Writer }{rw}, r)
}

// FlusherResponseWriter wraps ResponseWriter and implements http.Flusher.
// Use this when the underlying ResponseWriter may support flushing.
type FlusherResponseWriter struct {
	*ResponseWriter
	flusher http.Flusher
}

// NewFlusherResponseWriter creates a new FlusherResponseWriter.
// It checks if the underlying writer implements http.Flusher.
func NewFlusherResponseWriter(w http.ResponseWriter) *FlusherResponseWriter {
	rw := NewResponseWriter(w)
	var flusher http.Flusher
	if f, ok := w.(http.Flusher); ok {
		flusher = f
	}
	return &FlusherResponseWriter{
		ResponseWriter: rw,
		flusher:        flusher,
	}
}

// Flush implements http.Flusher. If the underlying ResponseWriter does not
// support flushing, this is a no-op.
func (frw *FlusherResponseWriter) Flush() {
	if frw.flusher != nil {
		frw.flusher.Flush()
	}
}

// Ensure interface compliance at compile time.
var (
	_ http.ResponseWriter                       = (*ResponseWriter)(nil)
	_ http.Flusher                              = (*ResponseWriter)(nil)
	_ http.Hijacker                             = (*ResponseWriter)(nil)
	_ http.Pusher                               = (*ResponseWriter)(nil)
	_ io.ReaderFrom                             = (*ResponseWriter)(nil)
	_ interface{ Unwrap() http.ResponseWriter } = (*ResponseWriter)(nil)
	_ http.Flusher                              = (*FlusherResponseWriter)(nil)
	_ http.Hijacker                             = (*FlusherResponseWriter)(nil)
	_ http.Pusher                               = (*FlusherResponseWriter)(nil)
	_ io.ReaderFrom                             = (*FlusherResponseWriter)(nil)
)
