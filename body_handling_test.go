package zerohttp

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/idempotency"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestbodysize"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestlogger"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestDefaultStack_OversizedBodyIsRejected(t *testing.T) {
	var readErr error
	var readBytes int

	app := New(Config{
		Logger:          slog.New(slog.DiscardHandler),
		RequestBodySize: requestbodysize.Config{MaxBytes: 8},
		RequestLogger: requestlogger.Config{
			LogRequestBody: true,
			MaxBodySize:    new(64),
		},
	})
	app.POST("/upload", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		body, err := io.ReadAll(r.Body)
		readBytes = len(body)
		readErr = err
		return err
	}))

	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("more than eight bytes"))
	// Use an unknown length so the limit is enforced while reading and the
	// handler observes the MaxBytesError instead of the early rejection.
	req.ContentLength = -1
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusRequestEntityTooLarge, rec.Code)
	zhtest.AssertTrue(t, readBytes <= 8)
	_, ok := errors.AsType[*http.MaxBytesError](readErr)
	zhtest.AssertTrue(t, ok)
}

func TestDefaultStack_RequestLoggerDoesNotTruncateBody(t *testing.T) {
	var got string

	app := New(Config{
		Logger:          slog.New(slog.DiscardHandler),
		RequestBodySize: requestbodysize.Config{MaxBytes: 1024},
		RequestLogger: requestlogger.Config{
			LogRequestBody: true,
			MaxBodySize:    new(5),
		},
	})
	app.POST("/upload", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return err
		}
		got = string(body)
		_, err = w.Write(body)
		return err
	}))

	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("hello world"))
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "hello world", got)
	zhtest.AssertEqual(t, "hello world", rec.Body.String())
}

func TestDefaultStack_IdempotencyOversizedBody(t *testing.T) {
	t.Run("body over hash limit reaches handler intact and is not cached", func(t *testing.T) {
		var calls int
		var bodies []string

		app := New(Config{
			Logger:          slog.New(slog.DiscardHandler),
			RequestBodySize: requestbodysize.Config{MaxBytes: 1024},
			RequestLogger: requestlogger.Config{
				LogRequestBody: true,
				MaxBodySize:    new(64),
			},
		})
		app.Use(idempotency.New(idempotency.Config{
			TTL:         time.Hour,
			MaxBodySize: new(int64(5)),
		}))
		app.POST("/upload", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			calls++
			body, err := io.ReadAll(r.Body)
			if err != nil {
				return err
			}
			bodies = append(bodies, string(body))
			return nil
		}))

		for range 2 {
			req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("0123456789"))
			req.Header.Set(httpx.HeaderIdempotencyKey, "oversized")
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			zhtest.AssertEqual(t, http.StatusOK, rec.Code)
		}

		zhtest.AssertEqual(t, 2, calls)
		zhtest.AssertEqual(t, []string{"0123456789", "0123456789"}, bodies)
	})

	t.Run("body over server limit returns 413 before the handler", func(t *testing.T) {
		called := false

		app := New(Config{
			Logger:          slog.New(slog.DiscardHandler),
			RequestBodySize: requestbodysize.Config{MaxBytes: 8},
			RequestLogger: requestlogger.Config{
				LogRequestBody: true,
				MaxBodySize:    new(64),
			},
		})
		app.Use(idempotency.New(idempotency.Config{TTL: time.Hour}))
		app.POST("/upload", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			called = true
			return nil
		}))

		req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("more than eight bytes"))
		req.Header.Set(httpx.HeaderIdempotencyKey, "too-large")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)

		zhtest.AssertEqual(t, http.StatusRequestEntityTooLarge, rec.Code)
		zhtest.AssertFalse(t, called)
	})
}
