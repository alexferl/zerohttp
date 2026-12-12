package rwutil

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
)

// ResponseBuffer is a non-thread-safe buffered ResponseWriter helper.
// Embed it in a middleware-specific wrapper that owns the mutex.
// It manages the buffering, overflow, header, body, flush, and hijack states.
type ResponseBuffer struct {
	http.ResponseWriter
	Buf           bytes.Buffer
	Status        int
	MaxBodySize   int64 // 0 means unlimited; negative values panic in NewResponseBuffer
	HasWritten    bool  // WriteHeader or Write was called
	HeaderWritten bool  // underlying ResponseWriter.WriteHeader was called
	Buffering     bool  // true while buffering, false when in pass-through mode
	Hijacked      bool  // the connection was taken over by Hijack
}

// NewResponseBuffer creates a new ResponseBuffer. A maxBodySize of 0 means
// unlimited buffering; a negative value panics.
func NewResponseBuffer(w http.ResponseWriter, maxBodySize int64) *ResponseBuffer {
	if maxBodySize < 0 {
		panic("rwutil: maxBodySize must not be negative")
	}
	return &ResponseBuffer{
		ResponseWriter: w,
		Status:         http.StatusOK,
		MaxBodySize:    maxBodySize,
		Buffering:      true,
	}
}

// Reset resets the buffer for reuse (for use with sync.Pool).
func (b *ResponseBuffer) Reset(w http.ResponseWriter) {
	b.ResponseWriter = w
	b.Buf.Reset()
	b.Status = http.StatusOK
	b.HasWritten = false
	b.HeaderWritten = false
	b.Buffering = true
	b.Hijacked = false
}

// WriteHeader captures the status code.
// Does NOT forward to underlying writer - caller decides when to commit.
// Informational responses are forwarded immediately and do not commit the
// final response.
func (b *ResponseBuffer) WriteHeader(status int) {
	if IsInformational(status) {
		b.ResponseWriter.WriteHeader(status)
		return
	}
	if b.HasWritten {
		return
	}
	b.HasWritten = true
	b.Status = status
}

// CommitHeader writes the status code to the underlying ResponseWriter.
// Caller should set response headers before calling this.
func (b *ResponseBuffer) CommitHeader() {
	if !b.HeaderWritten {
		b.ResponseWriter.WriteHeader(b.Status)
		b.HeaderWritten = true
	}
}

// Write buffers data until maxBodySize is reached, then switches to pass-through.
func (b *ResponseBuffer) Write(p []byte) (int, error) {
	if !b.HasWritten {
		b.WriteHeader(http.StatusOK)
	}
	if !b.Buffering {
		return b.ResponseWriter.Write(p)
	}
	if b.MaxBodySize > 0 && int64(b.Buf.Len()+len(p)) > b.MaxBodySize {
		// Switch to pass-through mode
		b.Buffering = false
		b.CommitHeader()
		if b.Buf.Len() > 0 {
			_, _ = b.ResponseWriter.Write(b.Buf.Bytes())
			b.Buf.Reset()
		}
		return b.ResponseWriter.Write(p)
	}
	return b.Buf.Write(p)
}

// Commit writes buffered status+body to the underlying writer.
// Caller should set response headers before calling this.
func (b *ResponseBuffer) Commit() {
	if !b.Buffering {
		return
	}
	b.Buffering = false
	b.CommitHeader()
	if b.Buf.Len() > 0 {
		_, _ = b.ResponseWriter.Write(b.Buf.Bytes())
		b.Buf.Reset()
	}
}

// FlushTo handles all three Flush cases. onFlush is called (while caller
// holds its lock) only when there is buffered content to commit, allowing
// the middleware to set final headers (ETag, Cache-Control, etc.) before
// CommitHeader fires.
func (b *ResponseBuffer) FlushTo(underlying http.Flusher, onFlush func()) {
	if b.Buffering {
		if onFlush != nil {
			onFlush()
		}
		b.Commit()
	}
	if underlying != nil {
		underlying.Flush()
	}
}

// Hijack implements http.Hijacker. A successful hijack records the state and
// stops buffering; the caller owns the connection from then on.
func (b *ResponseBuffer) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := b.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("response writer does not support hijacking")
	}
	conn, rw, err := hj.Hijack()
	if err == nil {
		b.Hijacked = true
		b.Buffering = false
	}
	return conn, rw, err
}

// Push implements http.Pusher.
func (b *ResponseBuffer) Push(target string, opts *http.PushOptions) error {
	if ps, ok := b.ResponseWriter.(http.Pusher); ok {
		return ps.Push(target, opts)
	}
	return errors.New("response writer does not support push")
}

// Unwrap returns the underlying ResponseWriter for http.ResponseController.
func (b *ResponseBuffer) Unwrap() http.ResponseWriter {
	return b.ResponseWriter
}

// ReadFrom implements io.ReaderFrom. Data is written through the buffer so
// the configured size limit and status tracking still apply.
func (b *ResponseBuffer) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{b}, r)
}

// Ensure interface compliance at compile time.
var (
	_ http.ResponseWriter                       = (*ResponseBuffer)(nil)
	_ http.Hijacker                             = (*ResponseBuffer)(nil)
	_ http.Pusher                               = (*ResponseBuffer)(nil)
	_ io.ReaderFrom                             = (*ResponseBuffer)(nil)
	_ interface{ Unwrap() http.ResponseWriter } = (*ResponseBuffer)(nil)
)
