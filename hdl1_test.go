package zerohttp

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/compress"
	"go.zerohttp.dev/zerohttp/v2/middleware/etag"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestHEAD_PreservesETag(t *testing.T) {
	app := New(Config{Logger: slog.New(slog.DiscardHandler)})
	app.Use(etag.New())
	app.GET("/data", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return R.JSON(w, http.StatusOK, M{"ok": true})
	}))

	get := httptest.NewRecorder()
	app.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/data", nil))
	zhtest.AssertEqual(t, http.StatusOK, get.Code)
	getETag := get.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, getETag)

	head := httptest.NewRecorder()
	app.ServeHTTP(head, httptest.NewRequest(http.MethodHead, "/data", nil))
	zhtest.AssertEqual(t, http.StatusOK, head.Code)
	zhtest.AssertEqual(t, getETag, head.Header().Get(httpx.HeaderETag))
}

func TestHEAD_PreservesCompressionHeaders(t *testing.T) {
	app := New(Config{Logger: slog.New(slog.DiscardHandler)})
	app.Use(compress.New())
	app.GET("/data", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return R.JSON(w, http.StatusOK, M{"ok": true})
	}))

	req := httptest.NewRequest(http.MethodHead, "/data", nil)
	req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, rec.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertContains(t, rec.Header().Get(httpx.HeaderVary), httpx.HeaderAcceptEncoding)
}

func TestHandlerFunc_CommittedErrorDoesNotWriteTwice(t *testing.T) {
	handler := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("partial"))
		return errors.New("late failure")
	})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertEqual(t, http.StatusCreated, rec.Code)
	zhtest.AssertEqual(t, "partial", rec.Body.String())
}

func TestHandlerFunc_CommittedErrorSkipsCustomHandler(t *testing.T) {
	called := false
	app := New(Config{
		Logger: slog.New(slog.DiscardHandler),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			called = true
			w.WriteHeader(http.StatusInternalServerError)
		},
	})
	app.GET("/partial", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("partial"))
		return errors.New("late failure")
	}))

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partial", nil))

	zhtest.AssertEqual(t, http.StatusAccepted, rec.Code)
	zhtest.AssertEqual(t, "partial", rec.Body.String())
	zhtest.AssertFalse(t, called)
}

func TestHandlerFunc_FlushedErrorDoesNotWriteTwice(t *testing.T) {
	handler := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		flusher, ok := w.(http.Flusher)
		zhtest.AssertTrue(t, ok)
		flusher.Flush()
		return errors.New("late failure")
	})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "", rec.Body.String())
}

func TestServer_CustomErrorHandler(t *testing.T) {
	var got error
	app := New(Config{
		Logger: slog.New(slog.DiscardHandler),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			got = err
			w.Header().Set("X-Custom-Error", "true")
			w.WriteHeader(http.StatusTeapot)
			_, _ = w.Write([]byte("custom error"))
		},
	})
	app.GET("/fail", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return errors.New("boom")
	}))

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/fail", nil))

	zhtest.AssertEqual(t, http.StatusTeapot, rec.Code)
	zhtest.AssertEqual(t, "custom error", rec.Body.String())
	zhtest.AssertEqual(t, "true", rec.Header().Get("X-Custom-Error"))
	zhtest.AssertEqual(t, "boom", got.Error())
}

func TestServer_ErrorUsesConfiguredLogger(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	app := New(Config{Logger: logger})
	app.GET("/fail", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return errors.New("logged-boom")
	}))

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/fail", nil))

	zhtest.AssertEqual(t, http.StatusInternalServerError, rec.Code)
	zhtest.AssertContains(t, logs.String(), "Handler error")
	zhtest.AssertContains(t, logs.String(), "logged-boom")
}
