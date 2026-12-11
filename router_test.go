package zerohttp

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/log"
	"github.com/alexferl/zerohttp/middleware/requestid"
	"github.com/alexferl/zerohttp/middleware/requestlogger"
	"github.com/alexferl/zerohttp/validator"
	"github.com/alexferl/zerohttp/zhtest"
)

func testMiddleware(name string, calls *[]string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			*calls = append(*calls, name)
			next.ServeHTTP(w, r)
		})
	}
}

func rejectMiddleware(status int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
		})
	}
}

func headerMiddleware(name, value string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(name, value)
			next.ServeHTTP(w, r)
		})
	}
}

func testHandler(message string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte(message)); err != nil {
			panic(fmt.Errorf("failed to write test response: %w", err))
		}
	}
}

// failWriteRecorder is a ResponseRecorder that fails on Write to simulate
// JSON encoding failures
type failWriteRecorder struct {
	*httptest.ResponseRecorder
	failWrite bool
}

func (f *failWriteRecorder) Write(p []byte) (int, error) {
	if f.failWrite {
		return 0, fmt.Errorf("simulated write failure")
	}
	return f.ResponseRecorder.Write(p)
}

func TestHandlerFunc(t *testing.T) {
	t.Run("success case", func(t *testing.T) {
		router := NewRouter()
		handler := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			return R.JSON(w, http.StatusOK, M{"message": "success"})
		})
		router.GET("/test", handler)

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusOK).BodyContains("success")
	})

	t.Run("error case", func(t *testing.T) {
		router := NewRouter()
		handler := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			return fmt.Errorf("test error")
		})
		router.GET("/error", handler)

		req := httptest.NewRequest(http.MethodGet, "/error", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		// Errors are now handled directly without panic
		zhtest.AssertWith(t, w).Status(http.StatusInternalServerError)
	})

	t.Run("no error", func(t *testing.T) {
		router := NewRouter()
		handler := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			_, err := w.Write([]byte("no error"))
			return err
		})
		router.GET("/noerror", handler)

		req := httptest.NewRequest(http.MethodGet, "/noerror", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusOK).
			Body("no error")
	})

	t.Run("with middleware", func(t *testing.T) {
		var calls []string
		mw := testMiddleware("error-handler-mw", &calls)
		router := NewRouter(mw)
		handler := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			calls = append(calls, "handler")
			return R.Text(w, http.StatusOK, "middleware test")
		})
		router.GET("/middleware", handler)

		req := httptest.NewRequest(http.MethodGet, "/middleware", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		expectedCalls := []string{"error-handler-mw", "handler"}
		zhtest.AssertEqual(t, calls, expectedCalls)
	})

	t.Run("HEAD request discards body writes", func(t *testing.T) {
		handler := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			// Headers are still sent for HEAD; net/http discards the body.
			return R.Text(w, http.StatusOK, "this should not appear in HEAD response")
		})

		router := NewRouter()
		router.GET("/", handler)

		srv := httptest.NewServer(router)
		defer srv.Close()

		resp, err := http.Head(srv.URL + "/")
		zhtest.AssertNoError(t, err)
		defer func() { _ = resp.Body.Close() }()

		body, err := io.ReadAll(resp.Body)
		zhtest.AssertNoError(t, err)

		zhtest.AssertEqual(t, http.StatusOK, resp.StatusCode)
		zhtest.AssertEqual(t, httpx.MIMETextPlainCharset, resp.Header.Get(httpx.HeaderContentType))
		zhtest.AssertEqual(t, "", string(body))
	})

	t.Run("interface compatibility", func(t *testing.T) {
		var _ http.Handler = HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			return nil
		})

		handler := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			return R.Text(w, http.StatusOK, "interface test")
		})
		mux := http.NewServeMux()
		mux.Handle("/interface", handler)

		req := httptest.NewRequest(http.MethodGet, "/interface", nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusOK)
	})

	t.Run("max bytes error returns 413", func(t *testing.T) {
		router := NewRouter()
		handler := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			// Simulate what happens when http.MaxBytesReader limit is exceeded
			return &http.MaxBytesError{Limit: 100}
		})
		router.POST("/upload", handler)

		req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("payload exceeding limit"))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusRequestEntityTooLarge).
			BodyContains("Payload Too Large").
			BodyContains("413")
	})
}

func TestJSONEncodingErrorLogged(t *testing.T) {
	testCases := []struct {
		name           string
		errorType      string
		handlerError   error
		expectedStatus int
	}{
		{
			name:           "validation error encoding failure",
			errorType:      "validation",
			handlerError:   &testValidationError{errors: map[string][]string{"field": {"invalid"}}},
			expectedStatus: http.StatusUnprocessableEntity,
		},
		{
			name:           "binding error encoding failure",
			errorType:      "binding",
			handlerError:   &validator.BindError{Err: fmt.Errorf("invalid JSON")},
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "generic error encoding failure",
			errorType:      "generic",
			handlerError:   fmt.Errorf("some internal error"),
			expectedStatus: http.StatusInternalServerError,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Create a test logger that captures log output
			testLogger := log.NewDefaultLogger()

			// Save original logger and restore after test
			originalLogger := log.GetGlobalLogger()
			log.SetGlobalLogger(testLogger)
			defer log.SetGlobalLogger(originalLogger)

			// Create a response recorder that fails on write
			recorder := &failWriteRecorder{
				ResponseRecorder: httptest.NewRecorder(),
				failWrite:        true,
			}

			// Call handleHandlerError directly
			handleHandlerError(recorder, tc.handlerError)

			// Verify the status was written before the write failure
			zhtest.AssertEqual(t, recorder.Code, tc.expectedStatus)

			// Note: We can't easily capture the log output from DefaultLogger
			// since it writes to stdout, but we verify the code path doesn't panic
			// and the status header was written. In a real scenario, the error
			// would be logged to stdout.
		})
	}
}

// testValidationError is a test implementation of ValidationErrorer
type testValidationError struct {
	errors map[string][]string
}

func (e *testValidationError) Error() string {
	return "validation failed"
}

func (e *testValidationError) ValidationErrors() map[string][]string {
	return e.errors
}

func TestNewRouter(t *testing.T) {
	t.Run("without middleware", func(t *testing.T) {
		router := NewRouter()
		zhtest.AssertNotNil(t, router)
		zhtest.AssertNotNil(t, router.Logger())

		cfg := router.Config()
		zhtest.AssertEqual(t, cfg.RequestID.Header, "X-Request-Id")
		zhtest.AssertNotNil(t, cfg.RequestID.Generator)
	})

	t.Run("with global middleware", func(t *testing.T) {
		var calls []string
		middleware1 := testMiddleware("mw1", &calls)
		middleware2 := testMiddleware("mw2", &calls)
		router := NewRouter(middleware1, middleware2)
		router.GET("/test", testHandler("response"))

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusOK)
		zhtest.AssertEqual(t, calls, []string{"mw1", "mw2"})
	})
}

func TestRouter_HTTPMethods(t *testing.T) {
	router := NewRouter()
	router.DELETE("/delete", testHandler("delete"))
	router.GET("/get", testHandler("get"))
	router.HEAD("/head", testHandler("head"))
	router.OPTIONS("/options", testHandler("options"))
	router.PATCH("/patch", testHandler("patch"))
	router.POST("/post", testHandler("post"))
	router.PUT("/put", testHandler("put"))
	router.CONNECT("/connect", testHandler("connect"))

	tests := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodConnect, "/connect", "connect"},
		{http.MethodDelete, "/delete", "delete"},
		{http.MethodGet, "/get", "get"},
		{http.MethodHead, "/head", ""},
		{http.MethodOptions, "/options", "options"},
		{http.MethodPatch, "/patch", "patch"},
		{http.MethodPost, "/post", "post"},
		{http.MethodPut, "/put", "put"},
	}

	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			if tt.method == http.MethodHead {
				zhtest.AssertWith(t, w).Status(http.StatusOK)
			} else {
				zhtest.AssertWith(t, w).
					Status(http.StatusOK).
					Body(tt.body)
			}
		})
	}
}

func TestRouter_Middleware(t *testing.T) {
	t.Run("route specific middleware", func(t *testing.T) {
		var calls []string
		globalMw := testMiddleware("global", &calls)
		routeMw1 := testMiddleware("route1", &calls)
		routeMw2 := testMiddleware("route2", &calls)
		router := NewRouter(globalMw)
		router.GET("/test", testHandler("response"), routeMw1, routeMw2)

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusOK)

		zhtest.AssertEqual(t, calls, []string{"global", "route1", "route2"})
	})

	t.Run("use method", func(t *testing.T) {
		var calls []string
		mw1 := testMiddleware("mw1", &calls)
		mw2 := testMiddleware("mw2", &calls)
		mw3 := testMiddleware("mw3", &calls)
		router := NewRouter(mw1)
		router.Use(mw2, mw3)
		router.GET("/test", testHandler("response"))

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertEqual(t, calls, []string{"mw1", "mw2", "mw3"})
	})

	t.Run("middleware order", func(t *testing.T) {
		var order []int
		mw1 := func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, 1)
				next.ServeHTTP(w, r)
				order = append(order, -1)
			})
		}
		mw2 := func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, 2)
				next.ServeHTTP(w, r)
				order = append(order, -2)
			})
		}
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, 0)
			_, _ = w.Write([]byte("ok"))
		})

		router := NewRouter()
		router.Use(mw1, mw2)
		router.GET("/test", handler)

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertEqual(t, order, []int{1, 2, 0, -2, -1})
	})
}

func TestRouter_GroupMiddlewareOnAutoResponses(t *testing.T) {
	var calls []string
	rootMw := testMiddleware("root", &calls)
	groupMw := testMiddleware("group", &calls)
	corsMw := headerMiddleware(httpx.HeaderAccessControlAllowOrigin, "*")
	rejectMw := rejectMiddleware(http.StatusUnauthorized)
	routeMw := headerMiddleware("X-Route", "yes")

	router := NewRouter(rootMw)
	router.Group(func(api Router) {
		api.Use(groupMw)
		api.GET("/items", testHandler("items"), routeMw)
	})
	router.Group(func(api Router) {
		api.Use(corsMw, groupMw, rejectMw)
		api.GET("/cors-items", testHandler("items"))
	})

	t.Run("plain OPTIONS uses only root middleware", func(t *testing.T) {
		calls = nil
		req := httptest.NewRequest(http.MethodOptions, "/items", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNoContent)
		zhtest.AssertNotEmpty(t, w.Header().Get(httpx.HeaderAllow))
		zhtest.AssertEqual(t, []string{"root"}, calls)
	})

	t.Run("405 uses only root middleware", func(t *testing.T) {
		calls = nil
		req := httptest.NewRequest(http.MethodDelete, "/items", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusMethodNotAllowed)
		zhtest.AssertEqual(t, "GET, HEAD, OPTIONS", w.Header().Get(httpx.HeaderAllow))
		zhtest.AssertEqual(t, []string{"root"}, calls)
	})

	t.Run("CORS preflight includes group headers without rejection", func(t *testing.T) {
		calls = nil
		req := httptest.NewRequest(http.MethodOptions, "/cors-items", nil)
		req.Header.Set(httpx.HeaderOrigin, "https://example.com")
		req.Header.Set(httpx.HeaderAccessControlRequestMethod, http.MethodGet)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNoContent)
		zhtest.AssertEqual(t, "*", w.Header().Get(httpx.HeaderAccessControlAllowOrigin))
		zhtest.AssertNotEmpty(t, w.Header().Get(httpx.HeaderAllow))
		// groupMw runs after rejectMw; rejectMw short-circuits, so only root
		// and group have recorded by then.
		zhtest.AssertEqual(t, []string{"root", "group"}, calls)
	})

	t.Run("route middleware not applied to auto responses", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/items", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertEmpty(t, w.Header().Get("X-Route"))
	})

	t.Run("404 uses root middleware only", func(t *testing.T) {
		calls = nil
		req := httptest.NewRequest(http.MethodGet, "/missing", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNotFound)
		zhtest.AssertEqual(t, []string{"root"}, calls)
	})
}

func TestRouter_FindMatchingRouteDeterministic(t *testing.T) {
	router := NewRouter()
	router.Group(func(g Router) {
		g.GET("/files/{name}", testHandler("wildcard"))
	})
	router.Group(func(g Router) {
		g.POST("/files/report.txt", testHandler("literal"))
	})

	for range 50 {
		req := httptest.NewRequest(http.MethodDelete, "/files/report.txt", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusMethodNotAllowed)
		zhtest.AssertEqual(t, "OPTIONS, POST", w.Header().Get(httpx.HeaderAllow))
	}
}

func TestRouter_Groups(t *testing.T) {
	t.Run("basic group", func(t *testing.T) {
		var calls []string
		globalMw := testMiddleware("global", &calls)
		groupMw := testMiddleware("group", &calls)
		router := NewRouter(globalMw)
		router.Group(func(api Router) {
			api.Use(groupMw)
			api.GET("/group/test", testHandler("group response"))
		})

		req := httptest.NewRequest(http.MethodGet, "/group/test", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusOK).
			Body("group response")

		zhtest.AssertEqual(t, calls, []string{"global", "group"})
	})

	t.Run("group isolation", func(t *testing.T) {
		var globalCalls []string
		var groupCalls []string
		globalMw := testMiddleware("global", &globalCalls)
		groupMw := testMiddleware("group", &groupCalls)
		router := NewRouter(globalMw)

		router.GET("/outside", testHandler("outside"))
		router.Group(func(api Router) {
			api.Use(groupMw)
			api.GET("/inside", testHandler("inside"))
		})

		// Test outside route
		req := httptest.NewRequest(http.MethodGet, "/outside", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertEqual(t, globalCalls, []string{"global"})
		zhtest.AssertEmpty(t, groupCalls)

		// Reset and test inside route
		globalCalls = nil
		groupCalls = nil
		req = httptest.NewRequest(http.MethodGet, "/inside", nil)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertEqual(t, globalCalls, []string{"global"})
		zhtest.AssertEqual(t, groupCalls, []string{"group"})
	})
}

func TestRouter_ErrorHandlers(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		router := NewRouter()
		router.GET("/exists", testHandler("exists"))

		req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusNotFound).
			Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)

		router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("Custom 404"))
		}))

		req = httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusNotFound).
			Body("Custom 404")
	})

	t.Run("custom 404 with JSON accept header", func(t *testing.T) {
		router := NewRouter()
		router.GET("/", testHandler("home"))

		router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("Custom 404"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
		req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		// Custom handler should be used even when client accepts JSON
		zhtest.AssertWith(t, w).
			Status(http.StatusNotFound).
			Body("Custom 404")
	})

	t.Run("method not allowed", func(t *testing.T) {
		router := NewRouter()
		router.GET("/test", testHandler("get"))
		router.POST("/test", testHandler("post"))

		req := httptest.NewRequest(http.MethodPut, "/test", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusMethodNotAllowed)

		allowHeader := w.Header().Get(httpx.HeaderAllow)
		zhtest.AssertTrue(t, allowHeader != "")
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodGet) && strings.Contains(allowHeader, http.MethodPost))

		router.MethodNotAllowed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusMethodNotAllowed)
			_, _ = w.Write([]byte("Custom 405"))
		}))

		req = httptest.NewRequest(http.MethodPut, "/test", nil)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusMethodNotAllowed).
			Body("Custom 405")
	})

	t.Run("custom 405 with JSON accept header", func(t *testing.T) {
		router := NewRouter()
		router.GET("/test", testHandler("get"))
		router.POST("/test", testHandler("post"))

		router.MethodNotAllowed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusMethodNotAllowed)
			_, _ = w.Write([]byte("Custom 405"))
		}))

		req := httptest.NewRequest(http.MethodPut, "/test", nil)
		req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		// Custom handler should be used even when client accepts JSON
		zhtest.AssertWith(t, w).
			Status(http.StatusMethodNotAllowed).
			Body("Custom 405")
	})

	t.Run("auto OPTIONS response", func(t *testing.T) {
		router := NewRouter()
		router.GET("/test", testHandler("get"))
		router.POST("/test", testHandler("post"))

		req := httptest.NewRequest(http.MethodOptions, "/test", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNoContent)

		allowHeader := w.Header().Get(httpx.HeaderAllow)
		zhtest.AssertTrue(t, allowHeader != "")
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodGet))
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodPost))
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodHead))
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodOptions))
	})

	t.Run("auto OPTIONS for unknown path returns 404", func(t *testing.T) {
		router := NewRouter()
		router.GET("/test", testHandler("get"))

		req := httptest.NewRequest(http.MethodOptions, "/unknown", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNotFound)
	})

	t.Run("explicit OPTIONS handler takes precedence", func(t *testing.T) {
		router := NewRouter()
		router.GET("/test", testHandler("get"))
		router.OPTIONS("/test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderAllow, "CUSTOM")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("custom options"))
		}))

		req := httptest.NewRequest(http.MethodOptions, "/test", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusOK).
			Body("custom options")

		zhtest.AssertEqual(t, w.Header().Get(httpx.HeaderAllow), "CUSTOM")
	})

	// Test JSON response even when write fails (no fallback to plain text)
	t.Run("default not found handler fallback", func(t *testing.T) {
		// Use a response writer that fails when writing the JSON body
		w := &failWriteRecorder{ResponseRecorder: httptest.NewRecorder(), failWrite: true}
		req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)

		// Now call the handler - returns JSON even if write fails
		defaultNotFoundHandler.ServeHTTP(w, req)

		zhtest.AssertEqual(t, w.Header().Get(httpx.HeaderContentType), httpx.MIMEApplicationProblemJSON)
	})

	t.Run("default method not allowed handler fallback", func(t *testing.T) {
		w := &failWriteRecorder{ResponseRecorder: httptest.NewRecorder(), failWrite: true}
		req := httptest.NewRequest(http.MethodPut, "/test", nil)

		defaultMethodNotAllowedHandler.ServeHTTP(w, req)

		zhtest.AssertEqual(t, w.Header().Get(httpx.HeaderContentType), httpx.MIMEApplicationProblemJSON)
	})

	// Test for parameterized routes returning 405 instead of 404
	t.Run("405 for parameterized routes", func(t *testing.T) {
		router := NewRouter()
		router.GET("/hello/{name}", testHandler("get"))

		// POST to a path that matches the parameterized route pattern
		// should return 405 (method not allowed), not 404 (not found)
		req := httptest.NewRequest(http.MethodPost, "/hello/as", nil)
		req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusMethodNotAllowed)

		zhtest.AssertEqual(t, w.Header().Get(httpx.HeaderContentType), httpx.MIMEApplicationProblemJSON)

		// Allow header should contain GET (and implicit HEAD)
		allowHeader := w.Header().Get(httpx.HeaderAllow)
		zhtest.AssertTrue(t, allowHeader != "")
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodGet))
	})

	t.Run("405 for parameterized routes with multiple methods", func(t *testing.T) {
		router := NewRouter()
		router.GET("/users/{id}", testHandler("get"))
		router.PUT("/users/{id}", testHandler("put"))
		router.DELETE("/users/{id}", testHandler("delete"))

		// POST should not be allowed
		req := httptest.NewRequest(http.MethodPost, "/users/123", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusMethodNotAllowed)

		// Allow header should contain all registered methods
		allowHeader := w.Header().Get(httpx.HeaderAllow)
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodGet))
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodPut))
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodDelete))
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodHead))
	})

	t.Run("OPTIONS for parameterized routes", func(t *testing.T) {
		router := NewRouter()
		router.GET("/items/{id}", testHandler("get"))
		router.POST("/items/{id}", testHandler("post"))

		// OPTIONS should return allowed methods
		req := httptest.NewRequest(http.MethodOptions, "/items/abc", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNoContent)

		allowHeader := w.Header().Get(httpx.HeaderAllow)
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodGet))
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodPost))
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodHead))
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodOptions))
	})

	t.Run("404 for non-matching parameterized paths", func(t *testing.T) {
		router := NewRouter()
		router.GET("/hello/{name}", testHandler("get"))

		// Different number of path segments should 404
		req := httptest.NewRequest(http.MethodGet, "/hello/foo/bar", nil)
		req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNotFound)

		// Content-Type should be JSON problem detail
		zhtest.AssertEqual(t, w.Header().Get(httpx.HeaderContentType), httpx.MIMEApplicationProblemJSON)
	})

	// Test wildcard patterns like /files/...
	t.Run("405 for wildcard routes", func(t *testing.T) {
		router := NewRouter()
		router.GET("/files/...", testHandler("get"))

		// POST to a path that matches the wildcard pattern
		req := httptest.NewRequest(http.MethodPost, "/files/docs/readme.txt", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusMethodNotAllowed)

		// Allow header should contain GET
		zhtest.AssertTrue(t, strings.Contains(w.Header().Get(httpx.HeaderAllow), http.MethodGet))
	})

	t.Run("OPTIONS for wildcard routes", func(t *testing.T) {
		router := NewRouter()
		router.GET("/static/...", testHandler("get"))

		// OPTIONS should return allowed methods
		req := httptest.NewRequest(http.MethodOptions, "/static/css/main.css", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNoContent)

		allowHeader := w.Header().Get(httpx.HeaderAllow)
		zhtest.AssertTrue(t, strings.Contains(allowHeader, http.MethodGet))
	})

	// Test wildcard with parameter like /api/{version}/...
	t.Run("405 for parameter with wildcard", func(t *testing.T) {
		router := NewRouter()
		router.GET("/api/{version}/...", testHandler("get"))

		// POST to a path that matches the pattern
		req := httptest.NewRequest(http.MethodPost, "/api/v1/users", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusMethodNotAllowed)
	})

	t.Run("OPTIONS for parameter with wildcard", func(t *testing.T) {
		router := NewRouter()
		router.GET("/api/{version}/...", testHandler("get"))

		// OPTIONS should work
		req := httptest.NewRequest(http.MethodOptions, "/api/v2/items", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNoContent)
	})
}

func TestMatchPattern(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		path    string
		want    bool
	}{
		{"exact match", "/hello", "/hello", true},
		{"exact mismatch", "/hello", "/world", false},
		{"param match", "/hello/{name}", "/hello/as", true},
		{"param different value", "/hello/{name}", "/hello/world", true},
		{"param no match - extra segments", "/hello/{name}", "/hello/foo/bar", false},
		{"param no match - missing segments", "/hello/{name}", "/hello", false},
		{"wildcard match single", "/files/...", "/files/readme.txt", true},
		{"wildcard match deep", "/files/...", "/files/a/b/c/d.txt", true},
		{"wildcard no match - less segments", "/files/...", "/other", false},
		{"param with wildcard", "/api/{version}/...", "/api/v1/users", true},
		{"param with wildcard deep", "/api/{version}/...", "/api/v2/a/b/c", true},
		{"static prefix mismatch", "/hello/{name}", "/world/test", false},
		{"multiple params", "/users/{id}/posts/{slug}", "/users/123/posts/hello", true},
		{"multiple params mismatch", "/users/{id}/posts/{slug}", "/users/123/comments/hello", false},
		{"wildcard not enough segments", "/files/...", "/", false},
		{"param with wildcard - root only", "/api/{version}/...", "/api/v1", true},
		{"empty path", "/hello", "", false},
		{"root only", "/", "/", true},
		{"root mismatch", "/", "/hello", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, matchPattern(tt.pattern, tt.path), tt.want)
		})
	}
}

func TestRouter_Configuration(t *testing.T) {
	t.Run("logger management", func(t *testing.T) {
		router := NewRouter()
		zhtest.AssertNotNil(t, router.Logger())

		customLogger := log.NewDefaultLogger()
		router.SetLogger(customLogger)
		zhtest.AssertEqual(t, router.Logger(), customLogger)

		router.SetLogger(nil)
		zhtest.AssertNil(t, router.Logger())
	})

	t.Run("config management", func(t *testing.T) {
		app := New(Config{
			RequestID: requestid.Config{
				Header:    "X-Custom-Request-Id",
				Generator: func() string { return "custom-id-12345" },
			},
		})

		// Test 404 response uses the server-level request ID defaults.
		req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusNotFound).
			Header("X-Custom-Request-Id", "custom-id-12345").
			HeaderNotExists("X-Request-Id")
	})
}

func TestRouter_EdgeCases(t *testing.T) {
	t.Run("root path", func(t *testing.T) {
		router := NewRouter()
		router.GET("/", testHandler("root"))

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusOK).
			Body("root")
	})

	t.Run("complex paths", func(t *testing.T) {
		router := NewRouter()
		router.GET("/api/v1/users", testHandler("users"))
		router.GET("/api/v1/users/{id}", testHandler("user by id"))
		router.GET("/api/v1/users/{id}/posts", testHandler("user posts"))

		tests := []struct {
			path     string
			expected string
		}{
			{"/api/v1/users", "users"},
			{"/api/v1/users/123", "user by id"},
			{"/api/v1/users/123/posts", "user posts"},
		}

		for _, tt := range tests {
			t.Run(tt.path, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodGet, tt.path, nil)
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)

				zhtest.AssertWith(t, w).
					Status(http.StatusOK).
					Body(tt.expected)
			})
		}
	})

	t.Run("concurrent access", func(t *testing.T) {
		router := NewRouter()
		router.GET("/test", testHandler("concurrent"))

		const numRequests = 100
		results := make(chan string, numRequests)
		for range numRequests {
			go func() {
				req := httptest.NewRequest(http.MethodGet, "/test", nil)
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				results <- w.Body.String()
			}()
		}

		for range numRequests {
			result := <-results
			zhtest.AssertEqual(t, result, "concurrent")
		}
	})
}

func TestUtilityFunctions(t *testing.T) {
	t.Run("defaultNotFoundHandler", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		defaultNotFoundHandler.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusNotFound).
			Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)
	})

	t.Run("defaultMethodNotAllowedHandler", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/test", nil)
		w := httptest.NewRecorder()
		defaultMethodNotAllowedHandler.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusMethodNotAllowed).
			Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)
	})

	t.Run("defaultNotFoundHandler body", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		defaultNotFoundHandler.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusNotFound).
			BodyContains(`"title":"Not Found"`).
			BodyContains(`"status":404`)
	})

	t.Run("allowedMethods", func(t *testing.T) {
		methods := map[string]bool{
			http.MethodGet:  true,
			http.MethodPost: true,
			http.MethodPut:  true,
		}
		result := allowedMethods(methods)

		for method := range methods {
			zhtest.AssertTrue(t, strings.Contains(result, method))
		}
		zhtest.AssertTrue(t, strings.Contains(result, http.MethodHead))
		zhtest.AssertTrue(t, strings.Contains(result, http.MethodOptions))
		zhtest.AssertEqual(t, len(strings.Split(result, ", ")), 5)
	})
}

//go:embed testdata/files
var testFilesFS embed.FS

func TestRouter_StaticFiles(t *testing.T) {
	t.Run("Files - embedded FS", func(t *testing.T) {
		router := NewRouter()
		router.Files("/static/", testFilesFS, "testdata/files")

		// Test serving a file
		req := httptest.NewRequest(http.MethodGet, "/static/test.txt", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusOK).
			BodyContains("test file content")

		// Test 404 for non-existent file
		req = httptest.NewRequest(http.MethodGet, "/static/nonexistent.txt", nil)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNotFound)
	})

	t.Run("Files - with trailing slash", func(t *testing.T) {
		router := NewRouter()
		router.Files("/assets", testFilesFS, "testdata/files") // No trailing slash

		req := httptest.NewRequest(http.MethodGet, "/assets/test.txt", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusOK)
	})

	t.Run("FilesDir - directory serving", func(t *testing.T) {
		router := NewRouter()
		router.FilesDir("/files/", "testdata/files")

		// Test serving a file
		req := httptest.NewRequest(http.MethodGet, "/files/test.txt", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusOK).
			BodyContains("test file content")

		// Test 404 for non-existent file
		req = httptest.NewRequest(http.MethodGet, "/files/nonexistent.txt", nil)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNotFound)
	})

	t.Run("FilesDir - without trailing slash", func(t *testing.T) {
		router := NewRouter()
		router.FilesDir("/downloads", "testdata/files") // No trailing slash

		req := httptest.NewRequest(http.MethodGet, "/downloads/test.txt", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusOK)
	})
}

func TestRouter_StaticDirectoryListings(t *testing.T) {
	t.Run("Files - disabled by default", func(t *testing.T) {
		router := NewRouter()
		router.Files("/static/", testFilesFS, "testdata/files")

		req := httptest.NewRequest(http.MethodGet, "/static/listing/", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusNotFound).
			BodyNotContains("child.txt")
	})

	t.Run("Files - enabled with config", func(t *testing.T) {
		router := NewRouter()
		router.Files("/static/", testFilesFS, "testdata/files")

		// SetConfig after registration must still take effect.
		cfg := DefaultConfig
		cfg.StaticDirectoryListings = true
		router.SetConfig(cfg)

		req := httptest.NewRequest(http.MethodGet, "/static/listing/", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusOK).
			BodyContains("child.txt")
	})

	t.Run("Files - directory index still served", func(t *testing.T) {
		router := NewRouter()
		router.Files("/static/", testFilesFS, "testdata/files")

		req := httptest.NewRequest(http.MethodGet, "/static/docs/", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusOK).
			BodyContains("docs index")
	})

	t.Run("FilesDir - disabled by default", func(t *testing.T) {
		dir := t.TempDir()
		zhtest.AssertNoError(t, os.Mkdir(filepath.Join(dir, "listing"), 0o755))
		zhtest.AssertNoError(t, os.WriteFile(filepath.Join(dir, "listing", "child.txt"), []byte("child"), 0o644))

		router := NewRouter()
		router.FilesDir("/files/", dir)

		for _, target := range []string{"/files/listing/", "/files/"} {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			zhtest.AssertWith(t, w).
				Status(http.StatusNotFound).
				BodyNotContains("child.txt")
		}
	})

	t.Run("FilesDir - enabled with config", func(t *testing.T) {
		dir := t.TempDir()
		zhtest.AssertNoError(t, os.Mkdir(filepath.Join(dir, "listing"), 0o755))
		zhtest.AssertNoError(t, os.WriteFile(filepath.Join(dir, "listing", "child.txt"), []byte("child"), 0o644))

		router := NewRouter()
		cfg := DefaultConfig
		cfg.StaticDirectoryListings = true
		router.SetConfig(cfg)
		router.FilesDir("/files/", dir)

		for target, entry := range map[string]string{
			"/files/listing/": "child.txt",
			"/files/":         "listing/",
		} {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			zhtest.AssertWith(t, w).
				Status(http.StatusOK).
				BodyContains(entry)
		}
	})

	t.Run("FilesDir - directory index still served", func(t *testing.T) {
		router := NewRouter()
		router.FilesDir("/files/", "testdata/files")

		req := httptest.NewRequest(http.MethodGet, "/files/docs/", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusOK).
			BodyContains("docs index")
	})
}

func TestRouter_StaticSymlinkEscape(t *testing.T) {
	outside := t.TempDir()
	secretPath := filepath.Join(outside, "secret.txt")
	zhtest.AssertNoError(t, os.WriteFile(secretPath, []byte("TOP SECRET"), 0o644))
	outsideDir := filepath.Join(outside, "private")
	zhtest.AssertNoError(t, os.Mkdir(outsideDir, 0o755))
	zhtest.AssertNoError(t, os.WriteFile(filepath.Join(outsideDir, "private.txt"), []byte("PRIVATE"), 0o644))

	root := t.TempDir()
	zhtest.AssertNoError(t, os.WriteFile(filepath.Join(root, "inside.txt"), []byte("inside"), 0o644))
	zhtest.AssertNoError(t, os.WriteFile(filepath.Join(root, "index.html"), []byte("spa index"), 0o644))

	if err := os.Symlink(secretPath, filepath.Join(root, "leak.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	zhtest.AssertNoError(t, os.Symlink(outsideDir, filepath.Join(root, "leakdir")))
	zhtest.AssertNoError(t, os.Symlink("inside.txt", filepath.Join(root, "alias.txt")))

	get := func(t *testing.T, router Router, target string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	t.Run("FilesDir rejects escaping file symlink", func(t *testing.T) {
		router := NewRouter()
		router.FilesDir("/files/", root)

		w := get(t, router, "/files/leak.txt")
		zhtest.AssertEqual(t, http.StatusNotFound, w.Code)
		zhtest.AssertNotContains(t, w.Body.String(), "TOP SECRET")
	})

	t.Run("FilesDir rejects escaping directory symlink", func(t *testing.T) {
		router := NewRouter()
		router.FilesDir("/files/", root)

		w := get(t, router, "/files/leakdir/private.txt")
		zhtest.AssertEqual(t, http.StatusNotFound, w.Code)
		zhtest.AssertNotContains(t, w.Body.String(), "PRIVATE")
	})

	t.Run("FilesDir serves relative symlink inside root", func(t *testing.T) {
		router := NewRouter()
		router.FilesDir("/files/", root)

		w := get(t, router, "/files/alias.txt")
		zhtest.AssertWith(t, w).
			Status(http.StatusOK).
			Body("inside")
	})

	t.Run("StaticDir rejects escaping file symlink", func(t *testing.T) {
		router := NewRouter()
		router.StaticDir(root, false)

		w := get(t, router, "/leak.txt")
		zhtest.AssertEqual(t, http.StatusNotFound, w.Code)
		zhtest.AssertNotContains(t, w.Body.String(), "TOP SECRET")
	})

	t.Run("StaticDir SPA fallback does not serve escape target", func(t *testing.T) {
		router := NewRouter()
		router.StaticDir(root, true)

		w := get(t, router, "/leak.txt")
		zhtest.AssertWith(t, w).
			Status(http.StatusOK).
			Body("spa index")
	})
}

//go:embed testdata/static
var testStaticFS embed.FS

func TestRouter_Static(t *testing.T) {
	t.Run("Static - with fallback and custom API prefix", func(t *testing.T) {
		router := NewRouter()
		router.Static(testStaticFS, "testdata/static", true, "/v1/", "/v2/")

		// Test custom API prefix exclusion
		req := httptest.NewRequest(http.MethodGet, "/v1/users", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNotFound)

		// Test second custom API prefix exclusion
		req = httptest.NewRequest(http.MethodGet, "/v2/users", nil)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNotFound)

		// Test that old API prefix doesn't work (should fallback to index.html)
		req = httptest.NewRequest(http.MethodGet, "/api/users", nil)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusOK)
	})

	t.Run("Static - without fallback", func(t *testing.T) {
		router := NewRouter()
		router.Static(testStaticFS, "testdata/static", false)

		// Set custom 404 handler
		router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("Custom 404 for missing file"))
		}))

		// Test serving existing file (should work)
		req := httptest.NewRequest(http.MethodGet, "/app.js", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusOK)

		// Test missing file (should use custom 404, not fallback to index.html)
		req = httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusNotFound).
			Body("Custom 404 for missing file")
	})

	t.Run("StaticDir - with fallback", func(t *testing.T) {
		router := NewRouter()
		router.StaticDir("testdata/static", true)

		// Test serving index.html for root
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusOK).
			BodyContains("<!DOCTYPE html>")

		// Test serving static asset
		req = httptest.NewRequest(http.MethodGet, "/app.js", nil)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusOK)

		// Test Static fallback (should serve index.html)
		req = httptest.NewRequest(http.MethodGet, "/dashboard", nil)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusOK).
			BodyContains("<!DOCTYPE html>")
	})

	t.Run("StaticDir - without fallback", func(t *testing.T) {
		router := NewRouter()
		router.StaticDir("testdata/static", false)

		// Set custom 404 handler
		router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("Static site 404"))
		}))

		// Test missing file (should use custom 404)
		req := httptest.NewRequest(http.MethodGet, "/missing-page", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusNotFound).
			Body("Static site 404")
	})

	t.Run("StaticDir - with custom API prefixes and fallback", func(t *testing.T) {
		router := NewRouter()
		router.StaticDir("testdata/static", true, "/custom-api/", "/other-api/")

		// Test custom API prefix exclusion
		req := httptest.NewRequest(http.MethodGet, "/custom-api/data", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNotFound)

		// Test second custom API prefix exclusion
		req = httptest.NewRequest(http.MethodGet, "/other-api/data", nil)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNotFound)
	})

	t.Run("Static - path traversal blocked", func(t *testing.T) {
		router := NewRouter()
		router.Static(testStaticFS, "testdata/static", false)

		// URL-encoded traversal - should be blocked (decoded to .. before check)
		req := httptest.NewRequest(http.MethodGet, "/..%2f..%2f..%2fetc/passwd", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		// Should return 404, not serve any file
		zhtest.AssertWith(t, w).Status(http.StatusNotFound)
	})

	t.Run("Static - panics on GET / conflict", func(t *testing.T) {
		router := NewRouter()
		router.GET("/", testHandler("root"))

		zhtest.AssertPanic(t, func() {
			router.Static(testStaticFS, "testdata/static", false)
		})
	})

	t.Run("StaticDir - panics on GET / conflict", func(t *testing.T) {
		router := NewRouter()
		router.GET("/", testHandler("root"))

		zhtest.AssertPanic(t, func() {
			router.StaticDir("testdata/static", false)
		})
	})

	t.Run("Static - panics on double Static() call", func(t *testing.T) {
		router := NewRouter()
		router.Static(testStaticFS, "testdata/static", false)

		zhtest.AssertPanic(t, func() {
			router.Static(testStaticFS, "testdata/static", false)
		})
	})

	t.Run("StaticDir - panics on double StaticDir() call", func(t *testing.T) {
		router := NewRouter()
		router.StaticDir("testdata/static", false)

		zhtest.AssertPanic(t, func() {
			router.StaticDir("testdata/static", false)
		})
	})

	t.Run("Duplicate route registration panics with clear message", func(t *testing.T) {
		router := NewRouter()
		router.GET("/test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("first"))
		}))

		zhtest.AssertPanic(t, func() {
			router.GET("/test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("second"))
			}))
		})
	})

	t.Run("Static file handler logs actual status codes", func(t *testing.T) {
		// This test verifies statusCapture captures actual response codes
		// rather than hardcoding 200
		router := NewRouter()
		router.StaticDir("testdata/static", false)

		// Request non-existent file - should log 404, not 200
		req := httptest.NewRequest(http.MethodGet, "/nonexistent.txt", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		zhtest.AssertEqual(t, w.Code, http.StatusNotFound)
	})
}

func TestRouter_StaticETag(t *testing.T) {
	getETag := func(t *testing.T, router Router, target string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		etag := w.Header().Get(httpx.HeaderETag)
		zhtest.AssertNotEqual(t, "", etag)
		zhtest.AssertFalse(t, strings.HasPrefix(etag, "W/"))
		return etag
	}

	requestWithETag := func(t *testing.T, router Router, target, etag string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set(httpx.HeaderIfNoneMatch, etag)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	t.Run("Files - embedded FS", func(t *testing.T) {
		router := NewRouter()
		router.Files("/static/", testFilesFS, "testdata/files")

		etag := getETag(t, router, "/static/test.txt")
		w := requestWithETag(t, router, "/static/test.txt", etag)
		zhtest.AssertEqual(t, http.StatusNotModified, w.Code)
		zhtest.AssertEqual(t, "", w.Body.String())
	})

	t.Run("FilesDir - directory", func(t *testing.T) {
		router := NewRouter()
		router.FilesDir("/files/", "testdata/files")

		etag := getETag(t, router, "/files/test.txt")
		w := requestWithETag(t, router, "/files/test.txt", etag)
		zhtest.AssertEqual(t, http.StatusNotModified, w.Code)
	})

	t.Run("Static - embedded FS", func(t *testing.T) {
		router := NewRouter()
		router.Static(testStaticFS, "testdata/static", false)

		etag := getETag(t, router, "/app.js")
		w := requestWithETag(t, router, "/app.js", etag)
		zhtest.AssertEqual(t, http.StatusNotModified, w.Code)
	})

	t.Run("Static - SPA fallback", func(t *testing.T) {
		router := NewRouter()
		router.Static(testStaticFS, "testdata/static", true)

		etag := getETag(t, router, "/dashboard")
		w := requestWithETag(t, router, "/dashboard", etag)
		zhtest.AssertEqual(t, http.StatusNotModified, w.Code)
	})

	t.Run("StaticDir - directory", func(t *testing.T) {
		router := NewRouter()
		router.StaticDir("testdata/static", false)

		etag := getETag(t, router, "/app.js")
		w := requestWithETag(t, router, "/app.js", etag)
		zhtest.AssertEqual(t, http.StatusNotModified, w.Code)
	})

	t.Run("Range requests", func(t *testing.T) {
		router := NewRouter()
		router.Static(testStaticFS, "testdata/static", false)
		etag := getETag(t, router, "/app.js")

		req := httptest.NewRequest(http.MethodGet, "/app.js", nil)
		req.Header.Set(httpx.HeaderRange, "bytes=0-6")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertEqual(t, http.StatusPartialContent, w.Code)
		zhtest.AssertEqual(t, "console", w.Body.String())
		zhtest.AssertEqual(t, "bytes 0-6/20", w.Header().Get(httpx.HeaderContentRange))

		// A strong ETag satisfies If-Range.
		req = httptest.NewRequest(http.MethodGet, "/app.js", nil)
		req.Header.Set(httpx.HeaderRange, "bytes=0-6")
		req.Header.Set(httpx.HeaderIfRange, etag)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertEqual(t, http.StatusPartialContent, w.Code)
		zhtest.AssertEqual(t, "console", w.Body.String())
	})
}

func TestStatusCapture(t *testing.T) {
	t.Run("captures status code", func(t *testing.T) {
		rec := httptest.NewRecorder()
		statusCap := &statusCapture{ResponseWriter: rec, status: http.StatusOK}

		statusCap.WriteHeader(http.StatusNotFound)

		zhtest.AssertEqual(t, statusCap.status, http.StatusNotFound)
		zhtest.AssertEqual(t, rec.Code, http.StatusNotFound)
	})

	t.Run("implements http.Flusher", func(t *testing.T) {
		rec := httptest.NewRecorder()
		statusCap := &statusCapture{ResponseWriter: rec, status: http.StatusOK}

		// Verify it implements http.Flusher
		flusher, ok := any(statusCap).(http.Flusher)
		zhtest.AssertTrue(t, ok)

		// Verify Flush doesn't panic
		flusher.Flush()
	})

	t.Run("Flush forwards to underlying Flusher", func(t *testing.T) {
		rec := httptest.NewRecorder()
		statusCap := &statusCapture{ResponseWriter: rec, status: http.StatusOK}

		// Recorder implements Flusher, Flush should work
		statusCap.Flush()

		// Should not panic and should complete without error
	})
}

func TestRouter_ServeMux(t *testing.T) {
	router := NewRouter()

	mux := router.ServeMux()
	zhtest.AssertNotNil(t, mux)

	mux.HandleFunc("GET /direct", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("direct handler"))
	})

	req := httptest.NewRequest(http.MethodGet, "/direct", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusOK).
		Body("direct handler")
}

func TestRouter_CONNECT_WebTransport(t *testing.T) {
	t.Run("CONNECT handler registration", func(t *testing.T) {
		router := NewRouter()

		handlerCalled := false
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handlerCalled = true
			w.WriteHeader(http.StatusOK)
		})

		router.CONNECT("/wt", handler)

		req := httptest.NewRequest(http.MethodConnect, "/wt", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		zhtest.AssertTrue(t, handlerCalled)

		zhtest.AssertWith(t, w).Status(http.StatusOK)
	})

	t.Run("CONNECT with middleware", func(t *testing.T) {
		router := NewRouter()

		var calls []string
		mw := func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, "middleware")
				next.ServeHTTP(w, r)
			})
		}

		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls = append(calls, "handler")
			w.WriteHeader(http.StatusOK)
		})

		router.CONNECT("/wt", handler, mw)

		req := httptest.NewRequest(http.MethodConnect, "/wt", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		zhtest.AssertEqual(t, calls, []string{"middleware", "handler"})
	})

	t.Run("CONNECT route not found", func(t *testing.T) {
		router := NewRouter()

		req := httptest.NewRequest(http.MethodConnect, "/not-registered", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNotFound)
	})

	t.Run("CONNECT WebTransport-like upgrade", func(t *testing.T) {
		router := NewRouter()

		upgradeCalled := false
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			zhtest.AssertEqual(t, r.Method, http.MethodConnect)
			upgradeCalled = true
			w.WriteHeader(http.StatusOK)
		})

		router.CONNECT("/wt", handler)

		req := httptest.NewRequest(http.MethodConnect, "/wt", nil)
		req.Header.Set(httpx.HeaderUpgrade, "webtransport")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		zhtest.AssertTrue(t, upgradeCalled)
	})
}

func TestShouldLogRequest(t *testing.T) {
	t.Run("returns true when Enabled is nil (default)", func(t *testing.T) {
		r := NewRouter().(*defaultRouter)
		r.SetConfig(Config{
			RequestLogger: requestlogger.Config{
				Enabled: nil, // use default
			},
		})

		zhtest.AssertTrue(t, r.shouldLogRequest())
	})

	t.Run("returns true when Enabled is explicitly true", func(t *testing.T) {
		r := NewRouter().(*defaultRouter)
		r.SetConfig(Config{
			RequestLogger: requestlogger.Config{
				Enabled: new(true),
			},
		})

		zhtest.AssertTrue(t, r.shouldLogRequest())
	})

	t.Run("returns false when Enabled is explicitly false", func(t *testing.T) {
		r := NewRouter().(*defaultRouter)
		r.SetConfig(Config{
			RequestLogger: requestlogger.Config{
				Enabled: new(false),
			},
		})

		zhtest.AssertFalse(t, r.shouldLogRequest())
	})

	t.Run("returns false when DisableDefaultMiddlewares is true", func(t *testing.T) {
		r := NewRouter().(*defaultRouter)
		r.SetConfig(Config{
			DisableDefaultMiddlewares: true,
			RequestLogger: requestlogger.Config{
				Enabled: new(true), // even if Enabled is true
			},
		})

		zhtest.AssertFalse(t, r.shouldLogRequest())
	})

	t.Run("returns true when DisableDefaultMiddlewares is false and Enabled is nil", func(t *testing.T) {
		r := NewRouter().(*defaultRouter)
		r.SetConfig(Config{
			DisableDefaultMiddlewares: false,
			RequestLogger: requestlogger.Config{
				Enabled: nil,
			},
		})

		zhtest.AssertTrue(t, r.shouldLogRequest())
	})
}

func TestJSONNotFoundHandler(t *testing.T) {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/not-found", nil)

	jsonNotFoundHandler(w, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusNotFound).
		Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON).
		BodyContains(`"title":"Not Found"`).
		BodyContains(`"status":404`)
}

func TestJSONMethodNotAllowedHandler(t *testing.T) {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/test", nil)

	// The Allow header should be set by the caller
	w.Header().Set(httpx.HeaderAllow, "GET, HEAD")

	jsonMethodNotAllowedHandler(w, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusMethodNotAllowed).
		Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON).
		Header(httpx.HeaderAllow, "GET, HEAD").
		BodyContains(`"title":"Method Not Allowed"`).
		BodyContains(`"status":405`)
}

// Concurrent access tests for race condition verification
// These tests verify the fixes for issues identified in ISSUES.md

func TestRouter_ConcurrentRouteRegistration(t *testing.T) {
	t.Run("concurrent route registration and request handling", func(t *testing.T) {
		router := NewRouter()

		// Pre-register some routes
		router.GET("/existing", testHandler("existing"))
		router.POST("/existing", testHandler("existing-post"))

		const numGoroutines = 50
		const iterations = 20

		done := make(chan struct{})

		// Goroutine 1: Register new routes continuously
		go func() {
			defer close(done)
			for i := range iterations {
				path := fmt.Sprintf("/new-route-%d", i)
				router.GET(path, testHandler(fmt.Sprintf("handler-%d", i)))
			}
		}()

		// Goroutines 2-N: Make requests to various paths
		var wg sync.WaitGroup
		for i := range numGoroutines {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for range iterations {
					// Request existing route
					req := httptest.NewRequest(http.MethodGet, "/existing", nil)
					w := httptest.NewRecorder()
					router.ServeHTTP(w, req)

					// Request non-existent route (triggers 404 handling with registeredRoutes access)
					req = httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
					w = httptest.NewRecorder()
					router.ServeHTTP(w, req)

					// Request with wrong method (triggers 405 handling with registeredRoutes access)
					req = httptest.NewRequest(http.MethodPut, "/existing", nil)
					w = httptest.NewRecorder()
					router.ServeHTTP(w, req)
				}
			}(i)
		}

		<-done
		wg.Wait()
	})

	t.Run("concurrent route registration to unique paths", func(t *testing.T) {
		router := NewRouter()

		const numGoroutines = 20
		const iterations = 10

		var wg sync.WaitGroup
		for i := range numGoroutines {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for j := range iterations {
					// Each goroutine registers unique paths to avoid ServeMux panic
					switch id % 4 {
					case 0:
						router.GET(fmt.Sprintf("/shared-%d-%d", id, j), testHandler("get"))
					case 1:
						router.POST(fmt.Sprintf("/shared-%d-%d", id, j), testHandler("post"))
					case 2:
						router.PUT(fmt.Sprintf("/shared-%d-%d", id, j), testHandler("put"))
					case 3:
						router.DELETE(fmt.Sprintf("/shared-%d-%d", id, j), testHandler("delete"))
					}
				}
			}(i)
		}

		// Concurrently make requests to registered and non-existent paths
		for i := range numGoroutines {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for range iterations {
					// Request to non-existent path (triggers 404 handling)
					req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
					w := httptest.NewRecorder()
					router.ServeHTTP(w, req)
				}
			}(i)
		}

		wg.Wait()
	})
}

func TestRouter_ConcurrentNotFoundChange(t *testing.T) {
	t.Run("concurrent NotFound handler changes", func(t *testing.T) {
		router := NewRouter()
		router.GET("/exists", testHandler("exists"))

		const numGoroutines = 30
		const iterations = 20

		var wg sync.WaitGroup

		// Goroutines that change the NotFound handler
		for i := range numGoroutines / 3 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for range iterations {
					router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.WriteHeader(http.StatusNotFound)
						_, _ = fmt.Fprintf(w, "custom-404-%d", id)
					}))
				}
			}(i)
		}

		// Goroutines that request non-existent paths
		for i := range numGoroutines {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for range iterations {
					req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
					w := httptest.NewRecorder()
					router.ServeHTTP(w, req)
				}
			}(i)
		}

		wg.Wait()
	})

	t.Run("concurrent MethodNotAllowed handler changes", func(t *testing.T) {
		router := NewRouter()
		router.GET("/test", testHandler("get"))
		router.POST("/test", testHandler("post"))

		const numGoroutines = 30
		const iterations = 20

		var wg sync.WaitGroup

		// Goroutines that change the MethodNotAllowed handler
		for i := range numGoroutines / 3 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for range iterations {
					router.MethodNotAllowed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.WriteHeader(http.StatusMethodNotAllowed)
						_, _ = fmt.Fprintf(w, "custom-405-%d", id)
					}))
				}
			}(i)
		}

		// Goroutines that trigger 405 responses
		for i := range numGoroutines {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for range iterations {
					req := httptest.NewRequest(http.MethodPut, "/test", nil)
					w := httptest.NewRecorder()
					router.ServeHTTP(w, req)
				}
			}(i)
		}

		wg.Wait()
	})
}

func TestRouter_ConcurrentGroupCreation(t *testing.T) {
	t.Run("concurrent Group() calls with handler changes", func(t *testing.T) {
		router := NewRouter()

		// Set up initial handlers
		router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("parent-404"))
		}))

		const numGoroutines = 20
		const iterations = 10

		var wg sync.WaitGroup

		// Goroutines that create groups
		for i := range numGoroutines {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for j := range iterations {
					router.Group(func(api Router) {
						// Register routes in group
						api.GET(fmt.Sprintf("/group-%d/route-%d", id, j), testHandler("group"))
					})
				}
			}(i)
		}

		// Goroutines that change handlers on parent
		for i := range numGoroutines / 2 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for range iterations {
					router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.WriteHeader(http.StatusNotFound)
						_, _ = fmt.Fprintf(w, "updated-404-%d", id)
					}))
				}
			}(i)
		}

		// Goroutines that make requests
		for i := range numGoroutines {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for range iterations {
					// Request non-existent path (triggers NotFound handler)
					req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
					w := httptest.NewRecorder()
					router.ServeHTTP(w, req)
				}
			}(i)
		}

		wg.Wait()
	})

	t.Run("concurrent group route registration and access", func(t *testing.T) {
		router := NewRouter()

		const numGoroutines = 30
		const iterations = 20

		var wg sync.WaitGroup

		// Create initial group
		router.Group(func(api Router) {
			api.GET("/api/v1/users", testHandler("users"))
			api.POST("/api/v1/users", testHandler("create-user"))
		})

		// Concurrently add more groups and routes
		for i := range numGoroutines / 2 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for j := range iterations {
					router.Group(func(api Router) {
						api.GET(fmt.Sprintf("/api/v%d/resource-%d", id, j), testHandler("resource"))
					})
				}
			}(i)
		}

		// Concurrently make requests to various paths
		for i := range numGoroutines {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for range iterations {
					// Request existing group route
					req := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
					w := httptest.NewRecorder()
					router.ServeHTTP(w, req)

					// Request with wrong method (405 path)
					req = httptest.NewRequest(http.MethodPut, "/api/v1/users", nil)
					w = httptest.NewRecorder()
					router.ServeHTTP(w, req)
				}
			}(i)
		}

		wg.Wait()
	})
}

func TestRouter_ConcurrentMixedOperations(t *testing.T) {
	t.Run("comprehensive mixed concurrent operations", func(t *testing.T) {
		router := NewRouter()

		// Set up initial state
		router.GET("/", testHandler("root"))
		router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("not-found"))
		}))
		router.MethodNotAllowed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusMethodNotAllowed)
			_, _ = w.Write([]byte("method-not-allowed"))
		}))

		const numWorkers = 10
		const iterations = 50

		var wg sync.WaitGroup

		// Worker 1: Register routes
		wg.Go(func() {
			for i := range iterations {
				router.GET(fmt.Sprintf("/route-%d", i), testHandler(fmt.Sprintf("handler-%d", i)))
				router.POST(fmt.Sprintf("/route-%d", i), testHandler(fmt.Sprintf("post-handler-%d", i)))
			}
		})

		// Worker 2: Create groups with routes
		wg.Go(func() {
			for i := range iterations {
				router.Group(func(api Router) {
					api.GET(fmt.Sprintf("/group-%d/item", i), testHandler("group-item"))
					api.Use(func(next http.Handler) http.Handler {
						return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
							next.ServeHTTP(w, r)
						})
					})
				})
			}
		})

		// Worker 3: Change NotFound handler
		wg.Go(func() {
			for i := range iterations {
				router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusNotFound)
					_, _ = fmt.Fprintf(w, "404-v%d", i)
				}))
			}
		})

		// Worker 4: Change MethodNotAllowed handler
		wg.Go(func() {
			for i := range iterations {
				router.MethodNotAllowed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusMethodNotAllowed)
					_, _ = fmt.Fprintf(w, "405-v%d", i)
				}))
			}
		})

		// Workers 5-10: Make various requests
		for workerID := range numWorkers - 4 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for i := range iterations {
					// Existing route
					req := httptest.NewRequest(http.MethodGet, "/", nil)
					w := httptest.NewRecorder()
					router.ServeHTTP(w, req)

					// Registered route
					req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/route-%d", i%10), nil)
					w = httptest.NewRecorder()
					router.ServeHTTP(w, req)

					// Non-existent route (404)
					req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/unknown-%d-%d", id, i), nil)
					w = httptest.NewRecorder()
					router.ServeHTTP(w, req)

					// Wrong method (405)
					req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/route-%d", i%10), nil)
					w = httptest.NewRecorder()
					router.ServeHTTP(w, req)

					// Group route
					req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/group-%d/item", i%10), nil)
					w = httptest.NewRecorder()
					router.ServeHTTP(w, req)
				}
			}(workerID)
		}

		wg.Wait()
	})
}

// TestDefaultNotFoundHandler_AcceptJSON verifies that the default NotFound handler
// returns Problem Detail when Accept header contains application/json.
func TestDefaultNotFoundHandler_AcceptJSON(t *testing.T) {
	router := NewRouter()

	// Make a request with Accept: application/json
	req := httptest.NewRequest(http.MethodGet, "/not-found", nil)
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// Should return JSON Problem Detail
	zhtest.AssertWith(t, w).
		Status(http.StatusNotFound).
		Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON).
		BodyContains(`"title":"Not Found"`).
		BodyContains(`"status":404`)
}

// TestDefaultNotFoundHandler_AcceptProblemJSON verifies that the default NotFound handler
// returns Problem Detail when Accept header contains application/problem+json.
func TestDefaultNotFoundHandler_AcceptProblemJSON(t *testing.T) {
	router := NewRouter()

	// Make a request with Accept: application/problem+json
	req := httptest.NewRequest(http.MethodGet, "/not-found", nil)
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationProblemJSON)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// Should return JSON Problem Detail
	zhtest.AssertWith(t, w).
		Status(http.StatusNotFound).
		Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON).
		BodyContains(`"title":"Not Found"`).
		BodyContains(`"status":404`)
}

// TestDefaultNotFoundHandler_NoAcceptHeader verifies that the default NotFound handler
// returns JSON when no Accept header is set.
func TestDefaultNotFoundHandler_NoAcceptHeader(t *testing.T) {
	router := NewRouter()

	// Make a request without Accept header
	req := httptest.NewRequest(http.MethodGet, "/not-found", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// Should return JSON by default
	zhtest.AssertWith(t, w).
		Status(http.StatusNotFound).
		Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON).
		BodyContains(`"title":"Not Found"`).
		BodyContains(`"status":404`)
}

// TestDefaultMethodNotAllowedHandler_AcceptJSON verifies that the default MethodNotAllowed handler
// returns Problem Detail when Accept header contains application/json.
func TestDefaultMethodNotAllowedHandler_AcceptJSON(t *testing.T) {
	router := NewRouter()
	router.GET("/test", testHandler("GET handler"))

	// Make a POST request with Accept: application/json
	req := httptest.NewRequest(http.MethodPost, "/test", nil)
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// Should return JSON Problem Detail
	zhtest.AssertWith(t, w).
		Status(http.StatusMethodNotAllowed).
		Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON).
		BodyContains(`"title":"Method Not Allowed"`).
		BodyContains(`"status":405`)
}

// TestDefaultMethodNotAllowedHandler_NoAcceptHeader verifies that the default MethodNotAllowed handler
// returns JSON when no Accept header is set.
func TestDefaultMethodNotAllowedHandler_NoAcceptHeader(t *testing.T) {
	router := NewRouter()
	router.GET("/test", testHandler("GET handler"))

	// Make a POST request without Accept header
	req := httptest.NewRequest(http.MethodPost, "/test", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// Should return JSON by default
	zhtest.AssertWith(t, w).
		Status(http.StatusMethodNotAllowed).
		Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON).
		BodyContains(`"title":"Method Not Allowed"`).
		BodyContains(`"status":405`)
}

func TestDefaultNotFoundHandler_PlainText(t *testing.T) {
	router := NewRouter()

	// Make a request with Accept: text/plain
	req := httptest.NewRequest(http.MethodGet, "/not-found", nil)
	req.Header.Set(httpx.HeaderAccept, httpx.MIMETextPlain)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// Should return plain text
	zhtest.AssertWith(t, w).
		Status(http.StatusNotFound).
		Header(httpx.HeaderContentType, httpx.MIMETextPlainCharset).
		BodyContains("Requested resource was not found")
}

func TestDefaultMethodNotAllowedHandler_PlainText(t *testing.T) {
	router := NewRouter()
	router.GET("/test", testHandler("GET handler"))

	// Make a POST request with Accept: text/plain
	req := httptest.NewRequest(http.MethodPost, "/test", nil)
	req.Header.Set(httpx.HeaderAccept, httpx.MIMETextPlain)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// Should return plain text
	zhtest.AssertWith(t, w).
		Status(http.StatusMethodNotAllowed).
		Header(httpx.HeaderContentType, httpx.MIMETextPlainCharset).
		BodyContains("HTTP method is not allowed")
}

func TestRouter_StaticCacheControl(t *testing.T) {
	router := NewRouter()
	router.SetConfig(Config{
		StaticCacheControl: func(name string, fallback bool) string {
			if fallback || name == "index.html" {
				return "no-cache"
			}
			return "public, max-age=31536000, immutable"
		},
	})
	router.Static(testStaticFS, "testdata/static", true)

	req := httptest.NewRequest(http.MethodGet, "/app.js", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertEqual(t, "public, max-age=31536000, immutable",
		w.Header().Get(httpx.HeaderCacheControl))

	req = httptest.NewRequest(http.MethodGet, "/some/client/route", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertEqual(t, "no-cache", w.Header().Get(httpx.HeaderCacheControl))
}

func TestRouter_FilesCacheControl(t *testing.T) {
	router := NewRouter()
	router.SetConfig(Config{
		StaticCacheControl: func(name string, fallback bool) string {
			if fallback {
				return "no-cache"
			}
			return "public, max-age=60"
		},
	})
	router.Files("/static/", testFilesFS, "testdata/files")

	req := httptest.NewRequest(http.MethodGet, "/static/test.txt", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertEqual(t, "public, max-age=60", w.Header().Get(httpx.HeaderCacheControl))
}

func TestRouter_StaticAPIPrefixSegments(t *testing.T) {
	router := NewRouter()
	router.Static(testStaticFS, "testdata/static", true, "/api/")

	// The bare prefix and paths below it are excluded from the SPA fallback.
	for _, path := range []string{"/api", "/api/", "/api/users"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		zhtest.AssertWith(t, w).Status(http.StatusNotFound)
	}

	// A path that merely starts with the same characters is not excluded.
	req := httptest.NewRequest(http.MethodGet, "/apix/users", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	zhtest.AssertWith(t, w).Status(http.StatusOK)
}

func TestRouter_StaticPrefixServesExistingFiles(t *testing.T) {
	router := NewRouter()
	router.Static(testStaticFS, "testdata/static", true, "/api/", "/assets/")

	// Existing files under a prefix are still served.
	req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	zhtest.AssertWith(t, w).Status(http.StatusOK).BodyContains("asset served")

	// Missing paths under a prefix do not fall back to the SPA shell.
	req = httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	zhtest.AssertWith(t, w).Status(http.StatusNotFound)

	// Other missing paths still fall back.
	req = httptest.NewRequest(http.MethodGet, "/client/route", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	zhtest.AssertWith(t, w).Status(http.StatusOK).BodyContains("<!DOCTYPE html>")
}

func TestRouter_StaticCacheControlAfterGroupRegistration(t *testing.T) {
	router := NewRouter()
	router.Group(func(g Router) {
		g.Static(testStaticFS, "testdata/static", true)
	})

	// Groups share the parent's config holder, so a later SetConfig applies.
	router.SetConfig(Config{
		StaticCacheControl: func(string, bool) string { return "max-age=60" },
	})

	req := httptest.NewRequest(http.MethodGet, "/app.js", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertEqual(t, "max-age=60", w.Header().Get(httpx.HeaderCacheControl))
}

func TestRouter_StaticCacheControlDirectoryIndex(t *testing.T) {
	router := NewRouter()
	router.SetConfig(Config{
		StaticCacheControl: func(name string, fallback bool) string { return "file:" + name },
	})
	router.FilesDir("/files/", "testdata/files")

	// A directory index gets the policy for the resolved index.html.
	req := httptest.NewRequest(http.MethodGet, "/files/", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	zhtest.AssertWith(t, w).Status(http.StatusOK).BodyContains("files index")
	zhtest.AssertEqual(t, "file:index.html", w.Header().Get(httpx.HeaderCacheControl))

	// A direct index.html request is a redirect, not a successful response.
	req = httptest.NewRequest(http.MethodGet, "/files/index.html", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	zhtest.AssertEqual(t, http.StatusMovedPermanently, w.Code)
	zhtest.AssertEqual(t, "", w.Header().Get(httpx.HeaderCacheControl))

	// A nested directory index uses its path relative to the served root.
	req = httptest.NewRequest(http.MethodGet, "/files/docs/", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	zhtest.AssertWith(t, w).Status(http.StatusOK).BodyContains("docs index")
	zhtest.AssertEqual(t, "file:docs/index.html", w.Header().Get(httpx.HeaderCacheControl))
}

func TestRouter_StaticCacheControlConcurrentSetConfig(t *testing.T) {
	router := NewRouter()
	router.SetConfig(Config{
		StaticCacheControl: func(string, bool) string { return "max-age=1" },
	})
	router.Static(testStaticFS, "testdata/static", true)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 200 {
			router.SetConfig(Config{
				StaticCacheControl: func(string, bool) string { return "max-age=2" },
			})
		}
	}()
	go func() {
		defer wg.Done()
		for range 200 {
			req := httptest.NewRequest(http.MethodGet, "/app.js", nil)
			router.ServeHTTP(httptest.NewRecorder(), req)
		}
	}()
	wg.Wait()
}

func TestHasPathPrefix(t *testing.T) {
	tests := []struct {
		path   string
		prefix string
		want   bool
	}{
		{"/api", "/api/", true},
		{"/api/notes", "/api/", true},
		{"/api", "/api", true},
		{"/apix", "/api", false},
		{"/apix/notes", "/api/", false},
		{"/anything", "/", true},
		{"/anything", "", false},
	}
	for _, tt := range tests {
		if got := hasPathPrefix(tt.path, tt.prefix); got != tt.want {
			t.Errorf("hasPathPrefix(%q, %q) = %v, want %v", tt.path, tt.prefix, got, tt.want)
		}
	}
}

type statErrorFile struct{}

func (statErrorFile) Stat() (fs.FileInfo, error) { return nil, fmt.Errorf("stat failed") }
func (statErrorFile) Read([]byte) (int, error)   { return 0, io.EOF }
func (statErrorFile) Close() error               { return nil }

type statErrorFS struct{}

func (statErrorFS) Open(string) (fs.File, error) { return statErrorFile{}, nil }

func TestConfigHolderNil(t *testing.T) {
	var h *configHolder
	zhtest.AssertEqual(t, "", h.get().Addr)
	h.set(Config{Addr: "ignored"})
	zhtest.AssertEqual(t, "", h.get().Addr)
}

func TestSetStaticCacheControlNil(t *testing.T) {
	w := httptest.NewRecorder()
	setStaticCacheControl(w, nil, "app.js", false)
	zhtest.AssertEqual(t, "", w.Header().Get(httpx.HeaderCacheControl))
}

func TestStatStaticPath_StatError(t *testing.T) {
	_, err := statStaticPath(statErrorFS{}, "file")
	zhtest.AssertNotNil(t, err)
}

func TestStaticInvalidEmbedDirPanics(t *testing.T) {
	t.Run("Files", func(t *testing.T) {
		defer func() {
			zhtest.AssertNotNil(t, recover())
		}()
		NewRouter().Files("/static/", testFilesFS, "../invalid")
	})

	t.Run("Static", func(t *testing.T) {
		defer func() {
			zhtest.AssertNotNil(t, recover())
		}()
		NewRouter().Static(testStaticFS, "../invalid", true)
	})
}

func TestStaticDirMissingDirectory(t *testing.T) {
	router := NewRouter()
	router.StaticDir(t.TempDir()+"/missing", true)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusNotFound, rr.Code)
}
