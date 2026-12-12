package rwutil

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// informationalRecorder records every status code, including 1xx responses.
type informationalRecorder struct {
	header http.Header
	codes  []int
	body   bytes.Buffer
}

func newInformationalRecorder() *informationalRecorder {
	return &informationalRecorder{header: make(http.Header)}
}

func (w *informationalRecorder) Header() http.Header {
	return w.header
}

func (w *informationalRecorder) WriteHeader(code int) {
	w.codes = append(w.codes, code)
}

func (w *informationalRecorder) Write(p []byte) (int, error) {
	return w.body.Write(p)
}

// flusherRecorder is a test ResponseWriter that implements http.Flusher
type flusherRecorder struct {
	*httptest.ResponseRecorder
	flushed bool
}

func (f *flusherRecorder) Flush() {
	f.flushed = true
}

func TestNewResponseWriter(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := NewResponseWriter(rec)

	zhtest.AssertEqual(t, http.StatusOK, rw.StatusCode())
	zhtest.AssertFalse(t, rw.HeaderWritten())
}

func TestResponseWriter_Committed(t *testing.T) {
	t.Run("write header", func(t *testing.T) {
		rw := NewResponseWriter(httptest.NewRecorder())
		zhtest.AssertFalse(t, rw.Committed())

		rw.WriteHeader(http.StatusNotFound)
		zhtest.AssertTrue(t, rw.Committed())
	})

	t.Run("write", func(t *testing.T) {
		rw := NewResponseWriter(httptest.NewRecorder())
		_, _ = rw.Write([]byte("body"))
		zhtest.AssertTrue(t, rw.Committed())
	})

	t.Run("flush", func(t *testing.T) {
		rec := &flusherRecorder{ResponseRecorder: httptest.NewRecorder()}
		rw := NewResponseWriter(rec)
		rw.Flush()
		zhtest.AssertTrue(t, rw.Committed())
	})

	t.Run("hijack", func(t *testing.T) {
		rec := &hijackerRecorder{ResponseRecorder: httptest.NewRecorder()}
		rw := NewResponseWriter(rec)
		_, _, err := rw.Hijack()
		zhtest.AssertNoError(t, err)
		zhtest.AssertTrue(t, rw.Committed())
	})

	t.Run("failed hijack does not commit", func(t *testing.T) {
		rw := NewResponseWriter(httptest.NewRecorder())
		_, _, err := rw.Hijack()
		zhtest.AssertError(t, err)
		zhtest.AssertFalse(t, rw.Committed())
	})
}

func TestResponseWriter_WriteHeader(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := NewResponseWriter(rec)

	rw.WriteHeader(http.StatusNotFound)

	zhtest.AssertEqual(t, http.StatusNotFound, rw.StatusCode())
	zhtest.AssertTrue(t, rw.HeaderWritten())
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
}

func TestResponseWriter_WriteHeader_MultipleCalls(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := NewResponseWriter(rec)

	rw.WriteHeader(http.StatusNotFound)
	rw.WriteHeader(http.StatusInternalServerError) // Should be ignored

	zhtest.AssertEqual(t, http.StatusNotFound, rw.StatusCode())
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
}

func TestResponseWriter_Write(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := NewResponseWriter(rec)

	data := []byte("hello world")
	n, err := rw.Write(data)
	zhtest.AssertNoError(t, err)

	zhtest.AssertEqual(t, len(data), n)
	zhtest.AssertEqual(t, http.StatusOK, rw.StatusCode())
	zhtest.AssertTrue(t, rw.HeaderWritten())
	zhtest.AssertEqual(t, "hello world", rec.Body.String())
}

func TestResponseWriter_Write_WithHeader(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := NewResponseWriter(rec)

	rw.WriteHeader(http.StatusCreated)
	n, err := rw.Write([]byte("created"))
	zhtest.AssertNoError(t, err)

	zhtest.AssertEqual(t, 7, n)
	zhtest.AssertEqual(t, http.StatusCreated, rw.StatusCode())
}

func TestResponseWriter_Header(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := NewResponseWriter(rec)

	rw.Header().Set("X-Custom-Header", "value")

	zhtest.AssertEqual(t, "value", rec.Header().Get("X-Custom-Header"))
}

func TestResponseWriter_Flush(t *testing.T) {
	tests := []struct {
		name              string
		underlyingFlusher bool
		expectFlushCalled bool
	}{
		{
			name:              "flush passes through to underlying Flusher",
			underlyingFlusher: true,
			expectFlushCalled: true,
		},
		{
			name:              "flush no-op when underlying doesn't implement Flusher",
			underlyingFlusher: false,
			expectFlushCalled: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var base http.ResponseWriter
			var flushCalled *bool

			if tt.underlyingFlusher {
				rec := &flusherRecorder{ResponseRecorder: httptest.NewRecorder()}
				base = rec
				flushCalled = &rec.flushed
			} else {
				rec := httptest.NewRecorder()
				base = rec
				flushCalled = new(bool)
			}

			// Wrap with ResponseWriter
			rw := NewResponseWriter(base)

			// Call Flush
			rw.Flush()

			zhtest.AssertEqual(t, tt.expectFlushCalled, *flushCalled)
		})
	}
}

// plainResponseWriter implements http.ResponseWriter but not http.Flusher.
type plainResponseWriter struct {
	header http.Header
}

func (w *plainResponseWriter) Header() http.Header         { return w.header }
func (w *plainResponseWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *plainResponseWriter) WriteHeader(int)             {}

func TestResponseWriter_FlushRecordsImplicitStatus(t *testing.T) {
	rec := &flusherRecorder{ResponseRecorder: httptest.NewRecorder()}
	rw := NewResponseWriter(rec)

	rw.Flush()

	zhtest.AssertTrue(t, rw.HeaderWritten())
	zhtest.AssertEqual(t, http.StatusOK, rw.StatusCode())
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestResponseWriter_FlushWithoutFlusherDoesNotCommit(t *testing.T) {
	rw := NewResponseWriter(&plainResponseWriter{header: make(http.Header)})

	rw.Flush()

	zhtest.AssertFalse(t, rw.Committed())
	zhtest.AssertFalse(t, rw.HeaderWritten())
}

func TestResponseWriter_Flush_SupportsSSE(t *testing.T) {
	rec := &flusherRecorder{ResponseRecorder: httptest.NewRecorder()}

	// Wrap with ResponseWriter
	rw := NewResponseWriter(rec)

	// Verify it implements Flusher
	var f http.Flusher
	f, ok := any(rw).(http.Flusher)
	zhtest.AssertTrue(t, ok)

	// Write and flush like SSE would
	rw.Header().Set(httpx.HeaderContentType, httpx.MIMETextEventStream)
	rw.WriteHeader(http.StatusOK)
	_, _ = rw.Write([]byte("data: hello\n\n"))
	f.Flush()

	zhtest.AssertTrue(t, rec.flushed)
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

type hijackerRecorder struct {
	*httptest.ResponseRecorder
	hijacked bool
}

func (h *hijackerRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h.hijacked = true
	return nil, nil, nil
}

type pusherRecorder struct {
	*httptest.ResponseRecorder
	target string
}

func (p *pusherRecorder) Push(target string, _ *http.PushOptions) error {
	p.target = target
	return nil
}

type readerFromRecorder struct {
	*httptest.ResponseRecorder
	readFrom bool
}

func (r *readerFromRecorder) ReadFrom(src io.Reader) (int64, error) {
	r.readFrom = true
	return io.Copy(r.ResponseRecorder, src)
}

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	readDeadline time.Time
}

func (d *deadlineRecorder) SetReadDeadline(t time.Time) error {
	d.readDeadline = t
	return nil
}

func TestResponseWriter_Unwrap(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := NewResponseWriter(rec)

	zhtest.AssertTrue(t, rw.Unwrap() == rec)
}

func TestResponseWriter_Hijack(t *testing.T) {
	rec := &hijackerRecorder{ResponseRecorder: httptest.NewRecorder()}
	rw := NewResponseWriter(rec)

	_, _, err := rw.Hijack()
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, rec.hijacked)

	rw = NewResponseWriter(httptest.NewRecorder())
	_, _, err = rw.Hijack()
	zhtest.AssertError(t, err)
}

func TestResponseWriter_Push(t *testing.T) {
	rec := &pusherRecorder{ResponseRecorder: httptest.NewRecorder()}
	rw := NewResponseWriter(rec)

	zhtest.AssertNoError(t, rw.Push("/style.css", nil))
	zhtest.AssertEqual(t, "/style.css", rec.target)

	rw = NewResponseWriter(httptest.NewRecorder())
	zhtest.AssertError(t, rw.Push("/style.css", nil))
}

func TestResponseWriter_ReadFrom(t *testing.T) {
	rec := &readerFromRecorder{ResponseRecorder: httptest.NewRecorder()}
	rw := NewResponseWriter(rec)

	n, err := rw.ReadFrom(bytes.NewReader([]byte("hello")))
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, int64(5), n)
	zhtest.AssertTrue(t, rec.readFrom)
	zhtest.AssertEqual(t, "hello", rec.Body.String())

	plain := httptest.NewRecorder()
	rw = NewResponseWriter(plain)

	n, err = rw.ReadFrom(bytes.NewReader([]byte("hello")))
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, int64(5), n)
	zhtest.AssertEqual(t, "hello", plain.Body.String())
	zhtest.AssertTrue(t, rw.HeaderWritten())
}

func TestResponseWriter_ResponseController(t *testing.T) {
	rec := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	rw := NewResponseWriter(rec)
	rc := http.NewResponseController(rw)

	deadline := time.Now()
	zhtest.AssertNoError(t, rc.SetReadDeadline(deadline))
	zhtest.AssertTrue(t, rec.readDeadline.Equal(deadline))

	hrec := &hijackerRecorder{ResponseRecorder: httptest.NewRecorder()}
	rc = http.NewResponseController(NewResponseWriter(hrec))
	_, _, err := rc.Hijack()
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, hrec.hijacked)
}

func TestIsInformational(t *testing.T) {
	zhtest.AssertTrue(t, IsInformational(http.StatusEarlyHints))
	zhtest.AssertTrue(t, IsInformational(100))
	zhtest.AssertFalse(t, IsInformational(http.StatusSwitchingProtocols))
	zhtest.AssertFalse(t, IsInformational(http.StatusOK))
	zhtest.AssertFalse(t, IsInformational(99))
	zhtest.AssertFalse(t, IsInformational(200))
}

func TestResponseWriter_Informational(t *testing.T) {
	rec := newInformationalRecorder()
	rw := NewResponseWriter(rec)

	rw.Header().Set(httpx.HeaderLink, "</styles.css>; rel=preload")
	rw.WriteHeader(http.StatusEarlyHints)
	rw.WriteHeader(http.StatusOK)

	zhtest.AssertEqual(t, []int{http.StatusEarlyHints, http.StatusOK}, rec.codes)
	zhtest.AssertEqual(t, http.StatusOK, rw.StatusCode())
	zhtest.AssertTrue(t, rw.HeaderWritten())
}
