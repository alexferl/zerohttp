package requestlogger

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/slogtest"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, errors.New("read failed")
}

const requestCompletedMessage = "Request completed"

func newCaptureLogger() (*slogtest.Handler, *slog.Logger) {
	handler := slogtest.New()
	return handler, handler.Logger()
}

func findFieldValue(fields map[string]any, key string) (any, bool) {
	value, found := fields[key]
	return value, found
}

type statusTestHandler struct {
	statusCode int
	delay      time.Duration
}

func (h *statusTestHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.delay > 0 {
		time.Sleep(h.delay)
	}
	if h.statusCode > 0 {
		w.WriteHeader(h.statusCode)
	}
	_, _ = w.Write([]byte("test response"))
}

// bodyReadingHandler consumes the request body before writing the status.
// Request body logging only captures bytes the handler actually reads.
func bodyReadingHandler(statusCode int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(statusCode)
	}
}

func TestRequestLogger_LogLevels(t *testing.T) {
	capture, logger := newCaptureLogger()
	middleware := New(Config{Logger: logger})

	t.Run("client error", func(t *testing.T) {
		handler := &statusTestHandler{statusCode: http.StatusNotFound}
		req := zhtest.NewRequest(http.MethodGet, "/notfound").Build()
		zhtest.TestMiddlewareWithHandler(middleware, handler, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelWarn)))
		value, found := findFieldValue(capture.Attrs(slog.LevelWarn, requestCompletedMessage), "status")
		zhtest.AssertTrue(t, found)
		zhtest.AssertEqual(t, http.StatusNotFound, value)
	})

	t.Run("server error", func(t *testing.T) {
		handler := &statusTestHandler{statusCode: http.StatusInternalServerError}
		req := zhtest.NewRequest(http.MethodGet, "/error").Build()
		zhtest.TestMiddlewareWithHandler(middleware, handler, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelError)))
		value, found := findFieldValue(capture.Attrs(slog.LevelError, requestCompletedMessage), "status")
		zhtest.AssertTrue(t, found)
		zhtest.AssertEqual(t, http.StatusInternalServerError, value)
	})

	t.Run("logErrors disabled", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := &statusTestHandler{statusCode: http.StatusInternalServerError}
		middleware := New(Config{Logger: logger, LogErrors: new(false)})

		req := zhtest.NewRequest(http.MethodGet, "/error").Build()
		zhtest.TestMiddlewareWithHandler(middleware, handler, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))
		zhtest.AssertEqual(t, 0, len(capture.Messages(slog.LevelError)))
	})
}

func TestRequestLogger_LogErrorsDefaultWithPartialConfig(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := &statusTestHandler{statusCode: http.StatusInternalServerError}
	middleware := New(Config{Logger: logger, Fields: []LogField{FieldMethod}})

	req := zhtest.NewRequest(http.MethodGet, "/error").Build()
	zhtest.TestMiddlewareWithHandler(middleware, handler, req)

	zhtest.AssertEqual(t, 0, len(capture.Messages(slog.LevelInfo)))
	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelError)))
}

func TestRequestLogger_FieldsAndDurations(t *testing.T) {
	capture, logger := newCaptureLogger()
	delay := 10 * time.Millisecond
	handler := &statusTestHandler{statusCode: http.StatusOK, delay: delay}
	middleware := New(Config{Logger: logger})(handler)

	req := zhtest.NewRequest(http.MethodGet, "/slow").Build()
	start := time.Now()
	zhtest.Serve(middleware, req)
	elapsed := time.Since(start)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

	fields := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
	value, found := findFieldValue(fields, "duration_ns")
	zhtest.AssertTrue(t, found)
	durationNS, ok := value.(int64)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, time.Duration(durationNS) >= delay)
	zhtest.AssertTrue(t, time.Duration(durationNS) <= elapsed+time.Millisecond)

	value, found = findFieldValue(fields, "duration_human")
	zhtest.AssertTrue(t, found)
	durationStr, ok := value.(string)
	zhtest.AssertTrue(t, ok)
	hasUnit := strings.Contains(durationStr, "ms") || strings.Contains(durationStr, "µs") || strings.Contains(durationStr, "ns")
	zhtest.AssertTrue(t, hasUnit)
}

func TestRequestLogger_EmptyPath(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := &statusTestHandler{statusCode: http.StatusOK}
	middleware := New(Config{Logger: logger})(handler)

	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	req.URL.Path = ""
	zhtest.Serve(middleware, req)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))
	fields := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
	value, found := findFieldValue(fields, "path")
	zhtest.AssertTrue(t, found)
	zhtest.AssertEqual(t, "/", value)
}

func TestRequestLogger_RequestIDField(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := &statusTestHandler{statusCode: http.StatusOK}
	middleware := New(Config{Logger: logger})(handler)

	req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("X-Request-Id", "test-123").Build()
	zhtest.Serve(middleware, req)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

	fields := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
	value, found := findFieldValue(fields, "request_id")
	zhtest.AssertTrue(t, found)
	zhtest.AssertEqual(t, "test-123", value)
}

func TestRequestLogger_NoRequestIDField(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := &statusTestHandler{statusCode: http.StatusOK}
	middleware := New(Config{Logger: logger})(handler)

	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	zhtest.Serve(middleware, req)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

	fields := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
	_, found := findFieldValue(fields, "request_id")
	zhtest.AssertFalse(t, found)
}

func TestRequestLogger_CustomFields(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := &statusTestHandler{statusCode: http.StatusOK}
	middleware := New(Config{
		Logger: logger,
		Fields: []LogField{
			FieldMethod, FieldPath, FieldStatus,
		},
	})(handler)

	req := zhtest.NewRequest(http.MethodPost, "/api/users").Build()
	zhtest.Serve(middleware, req)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

	fields := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
	expectedFields := []string{"method", "path", "status"}
	unexpectedFields := []string{"uri", "host", "protocol", "user_agent"}

	for _, field := range expectedFields {
		_, found := findFieldValue(fields, field)
		zhtest.AssertTrue(t, found)
	}
	for _, field := range unexpectedFields {
		_, found := findFieldValue(fields, field)
		zhtest.AssertFalse(t, found)
	}
}

func TestRequestLogger_ExcludedPaths(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := &statusTestHandler{statusCode: http.StatusOK}
	middleware := New(Config{Logger: logger, ExcludedPaths: []string{"/health", "/metrics"}})(handler)

	req1 := zhtest.NewRequest(http.MethodGet, "/health").Build()
	zhtest.Serve(middleware, req1)

	zhtest.AssertEqual(t, 0, len(capture.Messages(slog.LevelInfo)))

	req2 := zhtest.NewRequest(http.MethodGet, "/api").Build()
	zhtest.Serve(middleware, req2)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))
}

func TestRequestLogger_NilFields(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := &statusTestHandler{statusCode: http.StatusOK}
	middleware := New(Config{Logger: logger, Fields: nil})(handler)

	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	zhtest.Serve(middleware, req)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))
	fields := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
	_, found := findFieldValue(fields, "method")
	zhtest.AssertTrue(t, found)
}

func TestRequestLogger_MultipleOptions(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := &statusTestHandler{statusCode: http.StatusOK}
	middleware := New(Config{
		Logger: logger,
		Fields: []LogField{FieldPath},
	})(handler)

	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	zhtest.Serve(middleware, req)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))
	fields := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
	_, found := findFieldValue(fields, "method")
	zhtest.AssertFalse(t, found)
	_, found = findFieldValue(fields, "path")
	zhtest.AssertTrue(t, found)
}

func TestDefaultRequestLoggerConfig(t *testing.T) {
	cfg := DefaultConfig()
	zhtest.AssertTrue(t, *cfg.LogErrors)
	zhtest.AssertEqual(t, 13, len(cfg.Fields))
	zhtest.AssertEqual(t, 0, len(cfg.ExcludedPaths))

	expectedFields := []LogField{
		FieldMethod, FieldURI, FieldPath, FieldHost, FieldProtocol,
		FieldReferer, FieldUserAgent, FieldStatus, FieldDurationNS,
		FieldDurationHuman, FieldRemoteAddr, FieldClientIP, FieldRequestID,
	}
	zhtest.AssertEqual(t, expectedFields, cfg.Fields)
	zhtest.AssertEqual(t, 1024, *cfg.MaxBodySize)
	zhtest.AssertNotEmpty(t, cfg.SensitiveFields)
}

func TestRequestLogger_RequestBodyLogging(t *testing.T) {
	t.Run("enabled", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := bodyReadingHandler(http.StatusOK)
		middleware := New(Config{
			Logger:         logger,
			Fields:         []LogField{FieldMethod, FieldRequestBody},
			LogRequestBody: true,
		})(handler)

		req := zhtest.NewRequest(http.MethodPost, "/test").
			WithBytes([]byte(`{"name":"test","value":123}`)).
			WithHeader(httpx.HeaderContentType, "application/json").
			Build()
		zhtest.Serve(middleware, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

		value, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
		zhtest.AssertTrue(t, found)
		zhtest.AssertEqual(t, `{"name":"test","value":123}`, value)
	})

	t.Run("disabled by default", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := &statusTestHandler{statusCode: http.StatusOK}
		middleware := New(Config{Logger: logger})(handler)

		req := zhtest.NewRequest(http.MethodPost, "/test").
			WithBytes([]byte(`{"name":"test"}`)).
			Build()
		zhtest.Serve(middleware, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

		_, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
		zhtest.AssertFalse(t, found)
	})

	t.Run("body available to handler", func(t *testing.T) {
		_, logger := newCaptureLogger()

		// Handler that reads the body
		bodyReadingHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			_, _ = w.Write([]byte("read: " + string(body)))
		})

		middleware := New(Config{
			Logger:         logger,
			Fields:         []LogField{FieldMethod, FieldRequestBody},
			LogRequestBody: true,
		})(bodyReadingHandler)

		req := zhtest.NewRequest(http.MethodPost, "/test").
			WithBytes([]byte(`{"data":"value"}`)).
			Build()
		recorder := zhtest.Serve(middleware, req)

		// Verify handler could read the body
		zhtest.AssertContains(t, recorder.Body.String(), `{"data":"value"}`)
	})
}

func TestRequestLogger_ResponseBodyLogging(t *testing.T) {
	t.Run("enabled", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"status":"ok","id":123}`))
		})
		middleware := New(Config{
			Logger:          logger,
			Fields:          []LogField{FieldMethod, FieldResponseBody},
			LogResponseBody: true,
		})(handler)

		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		zhtest.Serve(middleware, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

		value, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "response_body")
		zhtest.AssertTrue(t, found)
		body, ok := value.(string)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertContains(t, body, `"status":"ok"`)
		zhtest.AssertContains(t, body, `"id":123`)
	})

	t.Run("disabled by default", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		})
		middleware := New(Config{Logger: logger})(handler)

		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		zhtest.Serve(middleware, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

		_, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "response_body")
		zhtest.AssertFalse(t, found)
	})

	t.Run("response still returned", func(t *testing.T) {
		_, logger := newCaptureLogger()
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`response data`))
		})
		middleware := New(Config{
			Logger:          logger,
			Fields:          []LogField{FieldStatus},
			LogResponseBody: true,
		})(handler)

		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		recorder := zhtest.Serve(middleware, req)

		zhtest.AssertEqual(t, "response data", recorder.Body.String())
	})
}

func TestRequestLogger_MaxBodySize(t *testing.T) {
	t.Run("request body truncated", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := bodyReadingHandler(http.StatusOK)
		middleware := New(Config{
			Logger:         logger,
			Fields:         []LogField{FieldRequestBody},
			LogRequestBody: true,
			MaxBodySize:    new(10),
		})(handler)

		req := zhtest.NewRequest(http.MethodPost, "/test").
			WithBytes([]byte(`this is a long request body`)).
			Build()
		zhtest.Serve(middleware, req)

		value, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
		zhtest.AssertTrue(t, found)
		// 10 chars + "..." = 13
		zhtest.AssertEqual(t, 13, len(value.(string)))
		zhtest.AssertTrue(t, strings.HasSuffix(value.(string), "..."))
	})

	t.Run("response body truncated", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`this is a long response body`))
		})
		middleware := New(Config{
			Logger:          logger,
			Fields:          []LogField{FieldResponseBody},
			LogResponseBody: true,
			MaxBodySize:     new(10),
		})(handler)

		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		zhtest.Serve(middleware, req)

		value, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "response_body")
		zhtest.AssertTrue(t, found)
		// 10 chars + "..." = 13
		zhtest.AssertEqual(t, 13, len(value.(string)))
		zhtest.AssertTrue(t, strings.HasSuffix(value.(string), "..."))
	})

	t.Run("unlimited body size", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`short`))
		})
		middleware := New(Config{
			Logger:          logger,
			Fields:          []LogField{FieldResponseBody},
			LogResponseBody: true,
			MaxBodySize:     new(-1), // Unlimited
		})(handler)

		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		zhtest.Serve(middleware, req)

		value, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "response_body")
		zhtest.AssertTrue(t, found)
		zhtest.AssertEqual(t, "short", value)
	})
}

func TestRequestLogger_SensitiveFieldMasking(t *testing.T) {
	t.Run("masks password field", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := bodyReadingHandler(http.StatusOK)
		middleware := New(Config{
			Logger:         logger,
			Fields:         []LogField{FieldRequestBody},
			LogRequestBody: true,
			MaxBodySize:    new(1024),
		})(handler)

		req := zhtest.NewRequest(http.MethodPost, "/login").
			WithBytes([]byte(`{"username":"admin","password":"secret123"}`)).
			Build()
		zhtest.Serve(middleware, req)

		value, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
		zhtest.AssertTrue(t, found)
		body := value.(string)
		zhtest.AssertNotContains(t, body, "secret123")
		zhtest.AssertContains(t, body, "[REDACTED]")
	})

	t.Run("masks token field", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"access_token":"abc123","refresh_token":"xyz789"}`))
		})
		middleware := New(Config{
			Logger:          logger,
			Fields:          []LogField{FieldResponseBody},
			LogResponseBody: true,
		})(handler)

		req := zhtest.NewRequest(http.MethodPost, "/token").Build()
		zhtest.Serve(middleware, req)

		value, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "response_body")
		zhtest.AssertTrue(t, found)
		body := value.(string)
		zhtest.AssertNotContains(t, body, "abc123")
		zhtest.AssertNotContains(t, body, "xyz789")
		zhtest.AssertEqual(t, 2, strings.Count(body, "[REDACTED]"))
	})

	t.Run("custom sensitive fields", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := bodyReadingHandler(http.StatusOK)
		middleware := New(Config{
			Logger:          logger,
			Fields:          []LogField{FieldRequestBody},
			LogRequestBody:  true,
			SensitiveFields: []string{"ssn", "credit_card"},
		})(handler)

		req := zhtest.NewRequest(http.MethodPost, "/payment").
			WithBytes([]byte(`{"name":"John","ssn":"123-45-6789","credit_card":"4111-1111-1111-1111"}`)).
			Build()
		zhtest.Serve(middleware, req)

		value, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
		zhtest.AssertTrue(t, found)
		body := value.(string)
		zhtest.AssertNotContains(t, body, "123-45-6789")
		zhtest.AssertNotContains(t, body, "4111-1111-1111-1111")
		// "name" should not be masked
		zhtest.AssertContains(t, body, "John")
	})

	t.Run("nested object masking", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := bodyReadingHandler(http.StatusOK)
		middleware := New(Config{
			Logger:         logger,
			Fields:         []LogField{FieldRequestBody},
			LogRequestBody: true,
		})(handler)

		req := zhtest.NewRequest(http.MethodPost, "/api").
			WithBytes([]byte(`{"user":{"password":"nested_secret","name":"John"},"data":"value"}`)).
			Build()
		zhtest.Serve(middleware, req)

		value, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
		zhtest.AssertTrue(t, found)
		body := value.(string)
		zhtest.AssertNotContains(t, body, "nested_secret")
		// "name" inside user should not be masked
		zhtest.AssertContains(t, body, "John")
	})

	t.Run("array of objects masking", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := bodyReadingHandler(http.StatusOK)
		middleware := New(Config{
			Logger:         logger,
			Fields:         []LogField{FieldRequestBody},
			LogRequestBody: true,
		})(handler)

		req := zhtest.NewRequest(http.MethodPost, "/api").
			WithBytes([]byte(`[{"id":1,"password":"pass1"},{"id":2,"password":"pass2"}]`)).
			Build()
		zhtest.Serve(middleware, req)

		value, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
		zhtest.AssertTrue(t, found)
		body := value.(string)
		zhtest.AssertNotContains(t, body, "pass1")
		zhtest.AssertNotContains(t, body, "pass2")
		// Check ids are preserved
		zhtest.AssertContains(t, body, `"id":1`)
		zhtest.AssertContains(t, body, `"id":2`)
	})

	t.Run("non-json body passthrough", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := bodyReadingHandler(http.StatusOK)
		middleware := New(Config{
			Logger:         logger,
			Fields:         []LogField{FieldRequestBody},
			LogRequestBody: true,
		})(handler)

		req := zhtest.NewRequest(http.MethodPost, "/api").
			WithBytes([]byte(`plain text body`)).
			Build()
		zhtest.Serve(middleware, req)

		value, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
		zhtest.AssertTrue(t, found)
		zhtest.AssertEqual(t, "plain text body", value)
	})

	t.Run("empty sensitive fields list", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := bodyReadingHandler(http.StatusOK)
		middleware := New(Config{
			Logger:          logger,
			Fields:          []LogField{FieldRequestBody},
			LogRequestBody:  true,
			SensitiveFields: []string{}, // Empty but not nil
		})(handler)

		req := zhtest.NewRequest(http.MethodPost, "/api").
			WithBytes([]byte(`{"password":"secret"}`)).
			Build()
		zhtest.Serve(middleware, req)

		value, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
		zhtest.AssertTrue(t, found)
		body := value.(string)
		// With empty sensitive fields list, password should NOT be masked
		zhtest.AssertContains(t, body, "secret")
	})
}

func TestMaskSensitiveData_NestedArray(t *testing.T) {
	in := `{"users":[{"password":"secret","name":"a"},[{"token":"t"}]]}`
	out := maskSensitiveData(in, []string{"password", "token"})

	zhtest.AssertNotContains(t, out, "secret")
	zhtest.AssertNotContains(t, out, `"t"`)
	zhtest.AssertContains(t, out, "[REDACTED]")
	zhtest.AssertContains(t, out, `"name":"a"`)
}

func TestMaskObject_Nil(t *testing.T) {
	zhtest.AssertNil(t, maskObject(nil, []string{"password"}))
	zhtest.AssertNil(t, maskArray(nil, []string{"password"}))
}

func TestRequestBodyRecorder(t *testing.T) {
	t.Run("nil and empty bodies", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		zhtest.AssertNil(t, newRequestBodyRecorder(req, 10))

		req.Body = nil
		zhtest.AssertNil(t, newRequestBodyRecorder(req, 10))
	})

	t.Run("non-positive max size disables capture", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("hello"))
		zhtest.AssertNil(t, newRequestBodyRecorder(req, 0))
	})

	t.Run("captures body without changing handler input", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("hello"))
		rec := newRequestBodyRecorder(req, 10)
		zhtest.AssertNotNil(t, rec)

		body, err := io.ReadAll(req.Body)
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, "hello", string(body))
		zhtest.AssertEqual(t, "hello", rec.bodyString())
	})

	t.Run("truncates only the captured copy", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("hello world"))
		rec := newRequestBodyRecorder(req, 5)
		zhtest.AssertNotNil(t, rec)

		body, err := io.ReadAll(req.Body)
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, "hello world", string(body))
		zhtest.AssertEqual(t, "hello...", rec.bodyString())
	})

	t.Run("read errors pass through", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.Body = io.NopCloser(failingReader{})
		rec := newRequestBodyRecorder(req, 10)
		zhtest.AssertNotNil(t, rec)

		_, err := io.ReadAll(req.Body)
		zhtest.AssertError(t, err)
		zhtest.AssertEqual(t, "", rec.bodyString())
	})
}

func TestBodyCapturingResponseWriter_Truncation(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := newBodyCapturingResponseWriter(rec, 5)

	_, _ = rw.Write([]byte("hello world"))
	_, _ = rw.Write([]byte("more"))
	zhtest.AssertEqual(t, "hello...", rw.bodyString())

	empty := &bodyCapturingResponseWriter{ResponseWriter: rwutil.NewResponseWriter(rec)}
	zhtest.AssertEqual(t, "", empty.bodyString())
}

func TestRequestLogger_BothBodies(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"echo":` + string(body) + `}`))
	})
	middleware := New(Config{
		Logger:          logger,
		Fields:          []LogField{FieldRequestBody, FieldResponseBody},
		LogRequestBody:  true,
		LogResponseBody: true,
	})(handler)

	req := zhtest.NewRequest(http.MethodPost, "/echo").
		WithBytes([]byte(`{"msg":"hello"}`)).
		Build()
	recorder := zhtest.Serve(middleware, req)

	// Verify handler works
	zhtest.AssertContains(t, recorder.Body.String(), `"msg":"hello"`)

	// Verify both bodies logged
	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

	_, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
	zhtest.AssertTrue(t, found)
	_, found = findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "response_body")
	zhtest.AssertTrue(t, found)
}

func TestRequestLogger_ExcludedPathsAndIncludedPathsPanic(t *testing.T) {
	zhtest.AssertPanicContains(t, func() {
		_ = New(Config{
			ExcludedPaths: []string{"/health"},
			IncludedPaths: []string{"/api/debug"},
		})
	}, "cannot set both ExcludedPaths and IncludedPaths")
}

func TestRequestLogger_IncludedPaths(t *testing.T) {
	t.Run("body logging only for included paths", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.ReadAll(r.Body)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		})
		middleware := New(Config{
			Logger:          logger,
			Fields:          []LogField{FieldPath, FieldRequestBody, FieldResponseBody},
			LogRequestBody:  true,
			LogResponseBody: true,
			IncludedPaths:   []string{"/api/debug"},
		})(handler)

		// Request to allowed path - bodies should be logged
		req1 := zhtest.NewRequest(http.MethodPost, "/api/debug").
			WithBytes([]byte(`{"test":"data"}`)).
			Build()
		zhtest.Serve(middleware, req1)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))
		_, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
		zhtest.AssertTrue(t, found)
		_, found = findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "response_body")
		zhtest.AssertTrue(t, found)

		// Request to non-allowed path - bodies should NOT be logged
		capture2, logger2 := newCaptureLogger()
		middleware2 := New(Config{
			Logger:          logger2,
			Fields:          []LogField{FieldPath, FieldRequestBody, FieldResponseBody},
			LogRequestBody:  true,
			LogResponseBody: true,
			IncludedPaths:   []string{"/api/debug"},
		})(handler)

		req2 := zhtest.NewRequest(http.MethodPost, "/api/other").
			WithBytes([]byte(`{"test":"data"}`)).
			Build()
		zhtest.Serve(middleware2, req2)

		zhtest.AssertEqual(t, 1, len(capture2.Messages(slog.LevelInfo)))
		_, found = findFieldValue(capture2.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
		zhtest.AssertFalse(t, found)
		_, found = findFieldValue(capture2.Attrs(slog.LevelInfo, requestCompletedMessage), "response_body")
		zhtest.AssertFalse(t, found)
	})

	t.Run("prefix matching for included paths", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.ReadAll(r.Body)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		})
		middleware := New(Config{
			Logger:          logger,
			Fields:          []LogField{FieldPath, FieldRequestBody, FieldResponseBody},
			LogRequestBody:  true,
			LogResponseBody: true,
			IncludedPaths:   []string{"/api/debug/"},
		})(handler)

		// Request to path under allowed prefix
		req := zhtest.NewRequest(http.MethodPost, "/api/debug/test").
			WithBytes([]byte(`{"test":"data"}`)).
			Build()
		zhtest.Serve(middleware, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))
		_, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
		zhtest.AssertTrue(t, found)
	})

	t.Run("empty included paths allows all", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.ReadAll(r.Body)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		})
		middleware := New(Config{
			Logger:          logger,
			Fields:          []LogField{FieldPath, FieldRequestBody, FieldResponseBody},
			LogRequestBody:  true,
			LogResponseBody: true,
			IncludedPaths:   []string{}, // Empty - should allow all
		})(handler)

		req := zhtest.NewRequest(http.MethodPost, "/api/anything").
			WithBytes([]byte(`{"test":"data"}`)).
			Build()
		zhtest.Serve(middleware, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))
		_, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
		zhtest.AssertTrue(t, found)
	})
}

type flusherRecorder struct {
	*httptest.ResponseRecorder
	flushed bool
}

func (f *flusherRecorder) Flush() {
	f.flushed = true
}

func TestRequestLogger_Flush(t *testing.T) {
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

			// Create bodyCapturingResponseWriter directly
			bcrw := &bodyCapturingResponseWriter{
				ResponseWriter: rwutil.NewResponseWriter(base),
			}

			// Call Flush
			bcrw.Flush()

			zhtest.AssertEqual(t, tt.expectFlushCalled, *flushCalled)
		})
	}
}

func TestRequestLogger_Flush_SupportsSSE(t *testing.T) {
	rec := &flusherRecorder{ResponseRecorder: httptest.NewRecorder()}

	middleware := New(Config{
		Logger: slogtest.New().Logger(),
		Fields: []LogField{FieldPath, FieldStatus},
	})
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Try to get a Flusher from the writer
		f, ok := w.(http.Flusher)
		zhtest.AssertTrue(t, ok)

		// Write and flush like SSE would
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextEventStream)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: hello\n\n"))
		f.Flush()
	}))

	req := httptest.NewRequest(http.MethodGet, "/events", nil)
	handler.ServeHTTP(rec, req)

	zhtest.AssertTrue(t, rec.flushed)
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestRequestLogger_CustomFieldsCallback(t *testing.T) {
	t.Run("custom fields from header", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := &statusTestHandler{statusCode: http.StatusOK}
		middleware := New(Config{
			Logger: logger,
			Fields: []LogField{FieldMethod, FieldPath},
			CustomFields: func(r *http.Request) []any {
				return []any{
					"api_key", r.Header.Get("X-API-Key"),
				}
			},
		})(handler)

		req := zhtest.NewRequest(http.MethodGet, "/api/users").
			WithHeader("X-API-Key", "secret-key-123").
			Build()
		zhtest.Serve(middleware, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

		fields := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
		value, found := findFieldValue(fields, "api_key")
		zhtest.AssertTrue(t, found)
		zhtest.AssertEqual(t, "secret-key-123", value)
	})

	type contextKey string

	const userIDKey contextKey = "user_id"
	t.Run("custom fields from context", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := &statusTestHandler{statusCode: http.StatusOK}
		middleware := New(Config{
			Logger: logger,
			Fields: []LogField{FieldMethod, FieldPath},
			CustomFields: func(r *http.Request) []any {
				if userID := r.Context().Value(userIDKey); userID != nil {
					return []any{"user_id", userID}
				}
				return nil
			},
		})(handler)

		req := zhtest.NewRequest(http.MethodGet, "/api/users").Build()
		req = req.WithContext(context.WithValue(req.Context(), userIDKey, "user-456"))
		zhtest.Serve(middleware, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

		fields := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
		value, found := findFieldValue(fields, "user_id")
		zhtest.AssertTrue(t, found)
		zhtest.AssertEqual(t, "user-456", value)
	})

	t.Run("nil custom fields callback", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := &statusTestHandler{statusCode: http.StatusOK}
		middleware := New(Config{
			Logger:       logger,
			Fields:       []LogField{FieldMethod, FieldPath},
			CustomFields: nil,
		})(handler)

		req := zhtest.NewRequest(http.MethodGet, "/api/users").Build()
		zhtest.Serve(middleware, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

		// Should only have the built-in fields
		fields := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
		_, found := findFieldValue(fields, "method")
		zhtest.AssertTrue(t, found)
		_, found = findFieldValue(fields, "path")
		zhtest.AssertTrue(t, found)
	})

	t.Run("empty custom fields returned", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := &statusTestHandler{statusCode: http.StatusOK}
		middleware := New(Config{
			Logger: logger,
			Fields: []LogField{FieldMethod, FieldPath},
			CustomFields: func(r *http.Request) []any {
				return []any{} // Empty slice
			},
		})(handler)

		req := zhtest.NewRequest(http.MethodGet, "/api/users").Build()
		zhtest.Serve(middleware, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

		// Should only have the built-in fields
		fields := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
		_, found := findFieldValue(fields, "method")
		zhtest.AssertTrue(t, found)
	})

	t.Run("multiple custom fields", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := &statusTestHandler{statusCode: http.StatusOK}
		middleware := New(Config{
			Logger: logger,
			Fields: []LogField{FieldMethod},
			CustomFields: func(r *http.Request) []any {
				return []any{
					"tenant_id", "tenant-123",
					"request_source", "internal",
					"api_version", "v2",
				}
			},
		})(handler)

		req := zhtest.NewRequest(http.MethodGet, "/api/users").Build()
		zhtest.Serve(middleware, req)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

		fields := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
		expectedFields := map[string]any{
			"tenant_id":      "tenant-123",
			"request_source": "internal",
			"api_version":    "v2",
		}

		for key, expectedValue := range expectedFields {
			value, found := findFieldValue(fields, key)
			zhtest.AssertTrue(t, found)
			zhtest.AssertEqual(t, expectedValue, value)
		}
	})

	t.Run("conditional custom fields", func(t *testing.T) {
		capture, logger := newCaptureLogger()
		handler := &statusTestHandler{statusCode: http.StatusOK}
		middleware := New(Config{
			Logger: logger,
			Fields: []LogField{FieldPath},
			CustomFields: func(r *http.Request) []any {
				var fields []any
				if strings.HasPrefix(r.URL.Path, "/admin/") {
					fields = append(fields, "access_level", "admin")
				}
				if r.Header.Get("X-Internal") == "true" {
					fields = append(fields, "request_source", "internal")
				}
				return fields
			},
		})(handler)

		// Request to admin path with internal header
		req1 := zhtest.NewRequest(http.MethodGet, "/admin/users").
			WithHeader("X-Internal", "true").
			Build()
		zhtest.Serve(middleware, req1)

		zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))

		fields := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
		_, found := findFieldValue(fields, "access_level")
		zhtest.AssertTrue(t, found)
		_, found = findFieldValue(fields, "request_source")
		zhtest.AssertTrue(t, found)

		// Request to non-admin path without internal header
		capture2, logger2 := newCaptureLogger()
		middleware2 := New(Config{
			Logger: logger2,
			Fields: []LogField{FieldPath},
			CustomFields: func(r *http.Request) []any {
				var fields []any
				if strings.HasPrefix(r.URL.Path, "/admin/") {
					fields = append(fields, "access_level", "admin")
				}
				if r.Header.Get("X-Internal") == "true" {
					fields = append(fields, "request_source", "internal")
				}
				return fields
			},
		})(handler)

		req2 := zhtest.NewRequest(http.MethodGet, "/api/users").Build()
		zhtest.Serve(middleware2, req2)

		zhtest.AssertEqual(t, 1, len(capture2.Messages(slog.LevelInfo)))

		fields2 := capture2.Attrs(slog.LevelInfo, requestCompletedMessage)
		_, found = findFieldValue(fields2, "access_level")
		zhtest.AssertFalse(t, found)
		_, found = findFieldValue(fields2, "request_source")
		zhtest.AssertFalse(t, found)
	})
}

func TestLog_UsesOriginalPath(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v2/users", nil)
	req = req.WithContext(mwutil.WithOriginalPath(req.Context(), "/users"))

	capture, logger := newCaptureLogger()
	Log(logger, Config{Fields: []LogField{FieldPath, FieldURI}}, nil, req, http.StatusOK, time.Millisecond, "", "")

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))
	path, ok := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "path")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/users", path)

	uri, ok := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "uri")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/v2/users", uri)
}

func TestRequestLogger_Disabled(t *testing.T) {
	capture, logger := newCaptureLogger()
	called := false

	handler := New(Config{Logger: logger, Enabled: new(false)})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))

	zhtest.Serve(handler, zhtest.NewRequest(http.MethodGet, "/users").Build())

	zhtest.AssertTrue(t, called)
	zhtest.AssertEqual(t, 0, len(capture.Messages(slog.LevelInfo)))
}

func TestLog_UsesOriginalPathAfterDownstreamRewrite(t *testing.T) {
	// The request logger wraps the versioning middleware, so it does not share
	// the request context that versioning sets. Versioning mutates URL.Path in
	// place, but RequestURI still holds the client-facing path.
	req := httptest.NewRequest(http.MethodGet, "/users?limit=10", nil)
	req.URL.Path = "/v2/users"

	capture, logger := newCaptureLogger()
	Log(logger, Config{Fields: []LogField{FieldPath, FieldURI}}, nil, req, http.StatusOK, time.Millisecond, "", "")

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelInfo)))
	path, ok := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "path")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/users", path)

	uri, ok := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "uri")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/users?limit=10", uri)
}
