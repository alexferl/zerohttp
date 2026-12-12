package sse

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestNewEventStream(t *testing.T) {
	t.Run("successfully creates SSE", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlainCharset)
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)
		defer func() { _ = stream.Close() }()

		// SSE owns the response headers; a middleware default Content-Type is
		// replaced. Connection is connection-specific and is not set.
		zhtest.AssertWith(t, w).
			Header(httpx.HeaderContentType, httpx.MIMETextEventStream).
			Header(httpx.HeaderCacheControl, "no-cache")
		zhtest.AssertEqual(t, "", w.Header().Get(httpx.HeaderConnection))

		// Setup does not commit or flush; the first event does.
		zhtest.AssertFalse(t, w.Flushed)
		zhtest.AssertEqual(t, 0, w.Body.Len())

		err = stream.Send(Event{Data: []byte("hello")})
		zhtest.AssertNoError(t, err)
		zhtest.AssertTrue(t, w.Flushed)
	})

	t.Run("returns error if headers already sent", func(t *testing.T) {
		w := &headerWrittenRecorder{
			ResponseRecorder: httptest.NewRecorder(),
			written:          true,
		}
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		_, err := New(w, r)
		zhtest.AssertError(t, err)
	})
}

// headerWrittenRecorder reports whether a response has been committed, like
// zerohttp's response writer.
type headerWrittenRecorder struct {
	*httptest.ResponseRecorder
	written bool
}

func (w *headerWrittenRecorder) HeaderWritten() bool { return w.written }

func TestEventStream_Send(t *testing.T) {
	t.Run("sends simple event", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{
			Data: []byte("hello world"),
		}

		err = stream.Send(event)
		zhtest.AssertNoError(t, err)

		// Check body
		zhtest.AssertWith(t, w).BodyContains("data: hello world\n")
	})

	t.Run("sends event with all fields", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{
			ID:    "123",
			Name:  "update",
			Data:  []byte("test data"),
			Retry: 5000 * time.Millisecond,
		}

		err = stream.Send(event)
		zhtest.AssertNoError(t, err)

		zhtest.AssertWith(t, w).
			BodyContains("id: 123\n").
			BodyContains("event: update\n").
			BodyContains("retry: 5000\n").
			BodyContains("data: test data\n")
	})

	t.Run("handles multi-line data", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{
			Data: []byte("line1\nline2\nline3"),
		}

		err = stream.Send(event)
		zhtest.AssertNoError(t, err)

		zhtest.AssertWith(t, w).BodyContains("data: line1\ndata: line2\ndata: line3\n")
	})

	t.Run("returns error after close", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		_ = stream.Close()

		event := Event{Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertError(t, err)
	})

	t.Run("rejects event ID with CR", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{ID: "abc\rdef", Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertError(t, err)
	})

	t.Run("rejects event ID with LF", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{ID: "abc\ndef", Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertError(t, err)
	})

	t.Run("rejects event ID with NULL", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{ID: "abc\x00def", Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertError(t, err)
	})

	t.Run("rejects event name with CR", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{Name: "update\rnotify", Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertError(t, err)
	})

	t.Run("rejects event name with LF", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{Name: "update\nnotify", Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertError(t, err)
	})
}

func TestEventStream_SendComment(t *testing.T) {
	t.Run("sends comment", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		err = stream.SendComment("keepalive")
		zhtest.AssertNoError(t, err)

		zhtest.AssertWith(t, w).BodyContains(": keepalive\n")
	})
}

func TestEventStream_SetRetry(t *testing.T) {
	t.Run("sets default retry", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)
		defer func() { _ = stream.Close() }()

		err = stream.SetRetry(10 * time.Second)
		zhtest.AssertNoError(t, err)

		// Send event without retry - should use default
		event := Event{Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertNoError(t, err)

		zhtest.AssertWith(t, w).BodyContains("retry: 10000\n")
	})
}

func TestEventStream_ContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil).WithContext(ctx)

	stream, err := New(w, r)
	zhtest.AssertNoError(t, err)

	// Cancel context
	cancel()
	time.Sleep(50 * time.Millisecond) // Let cancellation propagate

	// Send should fail after context cancellation
	event := Event{Data: []byte("test")}
	err = stream.Send(event)
	zhtest.AssertError(t, err)
}

// errorWriter is a ResponseWriter that fails on write
type errorWriter struct {
	http.ResponseWriter
	header http.Header
}

func (e *errorWriter) Header() http.Header {
	return e.header
}

func (e *errorWriter) Write([]byte) (int, error) {
	return 0, fmt.Errorf("write error")
}

func (e *errorWriter) WriteHeader(code int) {}

func TestEventStream_Send_WriteError(t *testing.T) {
	t.Run("returns error on write failure", func(t *testing.T) {
		header := make(http.Header)
		hew := &errorWriter{header: header}
		// Create a flusher that works
		f := &flusherWriter{ResponseWriter: hew, header: header}

		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream := &SSE{
			w:       f,
			flusher: f,
			ctx:     r.Context(),
			closed:  make(chan struct{}),
			cancel:  func() {},
		}

		event := Event{Data: []byte("test")}
		err := stream.Send(event)
		zhtest.AssertError(t, err)
	})
}

func TestEventStream_SendComment_WriteError(t *testing.T) {
	t.Run("returns error on write failure", func(t *testing.T) {
		header := make(http.Header)
		hew := &errorWriter{header: header}
		f := &flusherWriter{ResponseWriter: hew, header: header}

		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream := &SSE{
			w:       f,
			flusher: f,
			ctx:     r.Context(),
			closed:  make(chan struct{}),
			cancel:  func() {},
		}

		err := stream.SendComment("test")
		zhtest.AssertError(t, err)
	})
}

func TestEventStream_SendComment_ContextCancelled(t *testing.T) {
	t.Run("returns error when context cancelled", func(t *testing.T) {
		w := httptest.NewRecorder()
		ctx, cancel := context.WithCancel(context.Background())
		r := httptest.NewRequest(http.MethodGet, "/sse", nil).WithContext(ctx)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		cancel()
		time.Sleep(10 * time.Millisecond)

		err = stream.SendComment("test")
		zhtest.AssertError(t, err)
	})
}

func TestIsClientDisconnected(t *testing.T) {
	t.Run("returns false for active request", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		zhtest.AssertFalse(t, IsClientDisconnected(r))
	})

	t.Run("returns true for cancelled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		r := httptest.NewRequest(http.MethodGet, "/sse", nil).WithContext(ctx)

		cancel()
		time.Sleep(10 * time.Millisecond) // Let cancellation propagate

		zhtest.AssertTrue(t, IsClientDisconnected(r))
	})
}

func TestSSE_GoroutineCleanup(t *testing.T) {
	t.Run("monitor goroutine exits on close", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		// Close the stream
		err = stream.Close()
		zhtest.AssertNoError(t, err)

		// Wait for monitor goroutine to exit
		done := make(chan struct{})
		go func() {
			stream.WaitDone()
			close(done)
		}()

		select {
		case <-done:
			// Goroutine exited successfully
		case <-time.After(time.Second):
			zhtest.AssertFail(t, "monitor goroutine did not exit within timeout")
		}
	})

	t.Run("monitor goroutine exits on context cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil).WithContext(ctx)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		// Cancel the context
		cancel()

		// Wait for monitor goroutine to exit
		done := make(chan struct{})
		go func() {
			stream.WaitDone()
			close(done)
		}()

		select {
		case <-done:
			// Goroutine exited successfully
		case <-time.After(time.Second):
			zhtest.AssertFail(t, "monitor goroutine did not exit within timeout")
		}
	})

	t.Run("no goroutine leak on multiple create/close cycles", func(t *testing.T) {
		// Get initial goroutine count
		runtime.GC()
		time.Sleep(100 * time.Millisecond)
		initial := runtime.NumGoroutine()

		// Create and close many SSE connections
		for range 50 {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/sse", nil)

			stream, err := New(w, r)
			zhtest.AssertNoError(t, err)

			// Send an event
			_ = stream.Send(Event{Data: []byte("test")})

			// Close and wait for cleanup
			_ = stream.Close()
			stream.WaitDone()
		}

		// Give goroutines time to exit
		runtime.GC()
		time.Sleep(100 * time.Millisecond)

		final := runtime.NumGoroutine()

		zhtest.AssertEqual(t, initial, final)
	})

	t.Run("no goroutine leak on context cancellation", func(t *testing.T) {
		// Get initial goroutine count
		runtime.GC()
		time.Sleep(100 * time.Millisecond)
		initial := runtime.NumGoroutine()

		// Create and cancel many contexts
		for range 50 {
			ctx, cancel := context.WithCancel(context.Background())
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/sse", nil).WithContext(ctx)

			stream, err := New(w, r)
			zhtest.AssertNoError(t, err)

			// Cancel context and wait for cleanup
			cancel()
			stream.WaitDone()
		}

		// Give goroutines time to exit
		runtime.GC()
		time.Sleep(100 * time.Millisecond)

		final := runtime.NumGoroutine()

		zhtest.AssertEqual(t, initial, final)
	})
}
