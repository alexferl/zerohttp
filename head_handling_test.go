package zerohttp

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alexferl/zerohttp/log"
	"github.com/alexferl/zerohttp/zhtest"
)

func TestHEAD_PanicReturns500(t *testing.T) {
	app := New(Config{Logger: &log.NoopLogger{}})
	app.GET("/panic", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		panic("boom")
	}))

	req := httptest.NewRequest(http.MethodHead, "/panic", nil)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rec.Code)
}

func TestHEAD_BodyWritesAreNotBuffered(t *testing.T) {
	body := bytes.Repeat([]byte("x"), 1<<20)

	handler := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		_, err := w.Write(body)
		return err
	})

	w := &countingResponseWriter{header: make(http.Header)}
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/", nil))

	// The framework must not retain the body itself. Writes reach the
	// underlying writer, where net/http discards them for HEAD.
	zhtest.AssertEqual(t, len(body), w.written)
}

type countingResponseWriter struct {
	header  http.Header
	written int
}

func (w *countingResponseWriter) Header() http.Header {
	return w.header
}

func (w *countingResponseWriter) WriteHeader(int) {}

func (w *countingResponseWriter) Write(p []byte) (int, error) {
	w.written += len(p)
	return len(p), nil
}
