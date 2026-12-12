package rwutil

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestResponseBuffer_BasicWrite(t *testing.T) {
	t.Run("buffers data without writing to underlying", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		n, _ := buf.Write([]byte("hello"))
		zhtest.AssertEqual(t, 5, n)

		// Data should be buffered, not written to response
		zhtest.AssertEmpty(t, rec.Body.String())
		zhtest.AssertEqual(t, "hello", buf.Buf.String())
	})

	t.Run("implicit WriteHeader with 200 on Write", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		_, _ = buf.Write([]byte("hello"))

		zhtest.AssertEqual(t, http.StatusOK, buf.Status)
		zhtest.AssertTrue(t, buf.HasWritten)
	})

	t.Run("explicit WriteHeader sets status", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		buf.WriteHeader(http.StatusCreated)

		zhtest.AssertEqual(t, http.StatusCreated, buf.Status)
		zhtest.AssertTrue(t, buf.HasWritten)
	})

	t.Run("WriteHeader is idempotent", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		buf.WriteHeader(http.StatusCreated)
		buf.WriteHeader(http.StatusOK) // Should be ignored

		zhtest.AssertEqual(t, http.StatusCreated, buf.Status)
	})
}

func TestResponseBuffer_Commit(t *testing.T) {
	t.Run("Commit writes buffered data", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		_, _ = buf.Write([]byte("hello"))
		buf.Commit()

		zhtest.AssertEqual(t, "hello", rec.Body.String())
		zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	})

	t.Run("Commit with custom status", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		buf.WriteHeader(http.StatusCreated)
		_, _ = buf.Write([]byte("created"))
		buf.Commit()

		zhtest.AssertEqual(t, http.StatusCreated, rec.Code)
	})

	t.Run("Commit is idempotent", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		_, _ = buf.Write([]byte("hello"))
		buf.Commit()
		buf.Commit() // Second commit should be no-op

		zhtest.AssertEqual(t, "hello", rec.Body.String())
	})

	t.Run("CommitHeader only writes headers", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		buf.WriteHeader(http.StatusCreated)
		buf.ResponseWriter.Header().Set("X-Custom", "value")
		buf.CommitHeader()

		zhtest.AssertEqual(t, http.StatusCreated, rec.Code)
		zhtest.AssertEmpty(t, rec.Body.String())
		zhtest.AssertEqual(t, "value", rec.Header().Get("X-Custom"))
	})
}

func TestResponseBuffer_Overflow(t *testing.T) {
	t.Run("overflow switches to pass-through", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 10)

		// First write fits in buffer
		_, _ = buf.Write([]byte("hello"))

		// Second write causes overflow
		_, _ = buf.Write([]byte(" world this is long"))

		zhtest.AssertFalse(t, buf.Buffering)
		zhtest.AssertEqual(t, "hello world this is long", rec.Body.String())
	})

	t.Run("single large write triggers overflow", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 5)

		_, _ = buf.Write([]byte("hello world"))

		zhtest.AssertFalse(t, buf.Buffering)
		zhtest.AssertEqual(t, "hello world", rec.Body.String())
	})

	t.Run("overflow with custom status", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 5)

		buf.WriteHeader(http.StatusCreated)
		_, _ = buf.Write([]byte("hello world"))

		zhtest.AssertEqual(t, http.StatusCreated, rec.Code)
	})

	t.Run("zero max size means unlimited", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 0)

		_, _ = buf.Write([]byte("this is a long string that would overflow a small buffer"))

		zhtest.AssertTrue(t, buf.Buffering)
		zhtest.AssertEmpty(t, rec.Body.String())
	})
}

func TestResponseBuffer_FlushTo(t *testing.T) {
	t.Run("FlushTo commits buffered data", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		_, _ = buf.Write([]byte("hello"))
		buf.FlushTo(rec, nil)

		zhtest.AssertEqual(t, "hello", rec.Body.String())
	})

	t.Run("FlushTo calls onFlush callback", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		callbackCalled := false
		_, _ = buf.Write([]byte("hello"))
		buf.FlushTo(rec, func() {
			callbackCalled = true
			buf.ResponseWriter.Header().Set("X-Custom", "value")
		})

		zhtest.AssertTrue(t, callbackCalled)
		zhtest.AssertEqual(t, "value", rec.Header().Get("X-Custom"))
	})

	t.Run("FlushTo without buffering just flushes", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		// Simulate already committed state
		buf.Buffering = false
		buf.HeaderWritten = true

		callbackCalled := false
		buf.FlushTo(rec, func() {
			callbackCalled = true
		})

		zhtest.AssertFalse(t, callbackCalled)
	})

	t.Run("FlushTo with nil flusher doesn't panic", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		_, _ = buf.Write([]byte("hello"))
		buf.FlushTo(nil, nil) // Should not panic

		// Data should still be committed
		zhtest.AssertEqual(t, "hello", rec.Body.String())
	})
}

// mockHijacker is a mock ResponseWriter that supports Hijack
type mockHijacker struct {
	httptest.ResponseRecorder
	hijacked bool
}

func (m *mockHijacker) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	m.hijacked = true
	return nil, nil, nil
}

// mockPusher is a mock ResponseWriter that supports Push
type mockPusher struct {
	httptest.ResponseRecorder
	pushed bool
}

func (m *mockPusher) Push(target string, opts *http.PushOptions) error {
	m.pushed = true
	return nil
}

func TestResponseBuffer_Hijack(t *testing.T) {
	t.Run("Hijack delegates to underlying writer", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		// httptest.ResponseRecorder doesn't support hijacking, so we expect an error
		_, _, err := buf.Hijack()
		zhtest.AssertError(t, err)
	})

	t.Run("Hijack succeeds with hijacker", func(t *testing.T) {
		mock := &mockHijacker{}
		buf := NewResponseBuffer(mock, 1024)

		_, _, _ = buf.Hijack()
		zhtest.AssertTrue(t, mock.hijacked)
	})
}

func TestResponseBuffer_Push(t *testing.T) {
	t.Run("Push delegates to underlying writer", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		// httptest.ResponseRecorder doesn't support push
		err := buf.Push("/test", nil)
		zhtest.AssertError(t, err)
	})

	t.Run("Push succeeds with pusher", func(t *testing.T) {
		mock := &mockPusher{}
		buf := NewResponseBuffer(mock, 1024)

		_ = buf.Push("/test", nil)
		zhtest.AssertTrue(t, mock.pushed)
	})
}

func TestResponseBuffer_Reset(t *testing.T) {
	t.Run("Reset clears state for reuse", func(t *testing.T) {
		rec1 := httptest.NewRecorder()
		buf := NewResponseBuffer(rec1, 1024)

		_, _ = buf.Write([]byte("hello"))
		buf.HasWritten = true
		buf.HeaderWritten = true
		buf.Buffering = false

		rec2 := httptest.NewRecorder()
		buf.Reset(rec2)

		zhtest.AssertEqual(t, 0, buf.Buf.Len())
		zhtest.AssertEqual(t, http.StatusOK, buf.Status)
		zhtest.AssertFalse(t, buf.HasWritten)
		zhtest.AssertFalse(t, buf.HeaderWritten)
		zhtest.AssertTrue(t, buf.Buffering)
		zhtest.AssertEqual(t, rec2, buf.ResponseWriter)
	})
}

func TestResponseBuffer_MultipleWrites(t *testing.T) {
	t.Run("multiple small writes accumulate", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		_, _ = buf.Write([]byte("hello"))
		_, _ = buf.Write([]byte(" "))
		_, _ = buf.Write([]byte("world"))
		buf.Commit()

		zhtest.AssertEqual(t, "hello world", rec.Body.String())
	})

	t.Run("mixed buffered and pass-through writes", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 10)

		_, _ = buf.Write([]byte("hello"))      // buffered
		_, _ = buf.Write([]byte(" world"))     // triggers overflow
		_, _ = buf.Write([]byte(" more data")) // pass-through

		zhtest.AssertEqual(t, "hello world more data", rec.Body.String())
	})
}

func TestResponseBuffer_HeaderManipulation(t *testing.T) {
	t.Run("headers are forwarded to underlying writer", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		buf.ResponseWriter.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		_, _ = buf.Write([]byte("{}"))
		buf.Commit()

		zhtest.AssertEqual(t, "application/json", rec.Header().Get(httpx.HeaderContentType))
	})

	t.Run("headers set before WriteHeader are preserved", func(t *testing.T) {
		rec := httptest.NewRecorder()
		buf := NewResponseBuffer(rec, 1024)

		buf.ResponseWriter.Header().Set("X-Before", "1")
		buf.WriteHeader(http.StatusCreated)
		buf.ResponseWriter.Header().Set("X-After", "2")
		buf.Commit()

		zhtest.AssertEqual(t, "1", rec.Header().Get("X-Before"))
		zhtest.AssertEqual(t, "2", rec.Header().Get("X-After"))
	})
}

func BenchmarkResponseBuffer_Write(b *testing.B) {
	data := bytes.Repeat([]byte("a"), 1024)

	b.Run("buffered", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			buf := NewResponseBuffer(rec, 10240)
			_, _ = buf.Write(data)
			buf.Commit()
		}
	})

	b.Run("overflow", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			buf := NewResponseBuffer(rec, 512)
			_, _ = buf.Write(data)
		}
	})
}

func TestResponseBuffer_Unwrap(t *testing.T) {
	rec := httptest.NewRecorder()
	buf := NewResponseBuffer(rec, 1024)

	zhtest.AssertTrue(t, buf.Unwrap() == rec)
}

func TestResponseBuffer_ReadFrom(t *testing.T) {
	rec := httptest.NewRecorder()
	buf := NewResponseBuffer(rec, 1024)

	n, err := buf.ReadFrom(bytes.NewReader([]byte("hello")))
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, int64(5), n)
	zhtest.AssertTrue(t, buf.HasWritten)
	zhtest.AssertEqual(t, "hello", buf.Buf.String())
	zhtest.AssertEmpty(t, rec.Body.String())

	buf.Commit()
	zhtest.AssertEqual(t, "hello", rec.Body.String())
}

func TestResponseBuffer_ReadFromOverflow(t *testing.T) {
	rec := httptest.NewRecorder()
	buf := NewResponseBuffer(rec, 4)

	n, err := buf.ReadFrom(io.LimitReader(bytes.NewReader([]byte("hello")), 5))
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, int64(5), n)
	zhtest.AssertFalse(t, buf.Buffering)
	zhtest.AssertEqual(t, "hello", rec.Body.String())
}

func TestResponseBuffer_Informational(t *testing.T) {
	rec := newInformationalRecorder()
	buf := NewResponseBuffer(rec, 1024)

	buf.WriteHeader(http.StatusEarlyHints)
	zhtest.AssertEqual(t, []int{http.StatusEarlyHints}, rec.codes)
	zhtest.AssertFalse(t, buf.HasWritten)

	_, _ = buf.Write([]byte("hello"))
	zhtest.AssertEmpty(t, rec.body.String())

	buf.Commit()
	zhtest.AssertEqual(t, []int{http.StatusEarlyHints, http.StatusOK}, rec.codes)
	zhtest.AssertEqual(t, "hello", rec.body.String())
}

func TestNewResponseBuffer_NegativeMaxBodySizePanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = NewResponseBuffer(httptest.NewRecorder(), -1)
	})
}

type hijackableRecorder struct {
	*httptest.ResponseRecorder
	hijacked bool
}

func (h *hijackableRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h.hijacked = true
	return nil, nil, nil
}

func TestResponseBuffer_HijackRecordsState(t *testing.T) {
	base := &hijackableRecorder{ResponseRecorder: httptest.NewRecorder()}
	buf := NewResponseBuffer(base, 1024)

	_, _, err := buf.Hijack()
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, buf.Hijacked)
	zhtest.AssertFalse(t, buf.Buffering)
	zhtest.AssertTrue(t, base.hijacked)

	// A hijacked buffer must not write a buffered response later.
	_, _ = buf.Buf.WriteString("ignored")
	buf.Commit()
	zhtest.AssertEmpty(t, base.Body.String())
}

func TestResponseBuffer_FailedHijackDoesNotRecordState(t *testing.T) {
	buf := NewResponseBuffer(httptest.NewRecorder(), 1024)

	_, _, err := buf.Hijack()
	zhtest.AssertError(t, err)
	zhtest.AssertFalse(t, buf.Hijacked)
	zhtest.AssertTrue(t, buf.Buffering)
}
