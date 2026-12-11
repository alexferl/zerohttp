package zerohttp

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/slogtest"
	"go.zerohttp.dev/zerohttp/v2/log"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestid"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestlogger"
	"go.zerohttp.dev/zerohttp/v2/validator"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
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
			capture := slogtest.New()
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req = req.WithContext(log.WithLogger(req.Context(), capture.Logger()))

			// Create a response recorder that fails on write
			recorder := &failWriteRecorder{
				ResponseRecorder: httptest.NewRecorder(),
				failWrite:        true,
			}

			// Call handleHandlerError directly
			handleHandlerError(recorder, req, tc.handlerError)

			// Verify the status was written before the write failure
			zhtest.AssertEqual(t, recorder.Code, tc.expectedStatus)

			// The response encoding failure is logged.
			zhtest.AssertNotEmpty(t, capture.Messages(slog.LevelError))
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

		cfg := router.(*defaultRouter).config.get()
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

func TestRouterInterfaceHasNoOwnershipMethods(t *testing.T) {
	routerType := reflect.TypeFor[Router]()
	for _, name := range []string{"Logger", "SetLogger", "Config", "SetConfig"} {
		_, found := routerType.MethodByName(name)
		zhtest.AssertFalse(t, found)
	}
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
		r := newRouterWithConfig(slog.Default(), Config{
			RequestLogger: requestlogger.Config{
				Enabled: nil, // use default
			},
		}).(*defaultRouter)

		zhtest.AssertTrue(t, r.shouldLogRequest())
	})

	t.Run("returns true when Enabled is explicitly true", func(t *testing.T) {
		r := newRouterWithConfig(slog.Default(), Config{
			RequestLogger: requestlogger.Config{
				Enabled: new(true),
			},
		}).(*defaultRouter)

		zhtest.AssertTrue(t, r.shouldLogRequest())
	})

	t.Run("returns false when Enabled is explicitly false", func(t *testing.T) {
		r := newRouterWithConfig(slog.Default(), Config{
			RequestLogger: requestlogger.Config{
				Enabled: new(false),
			},
		}).(*defaultRouter)

		zhtest.AssertFalse(t, r.shouldLogRequest())
	})

	t.Run("returns false when DisableDefaultMiddlewares is true", func(t *testing.T) {
		r := newRouterWithConfig(slog.Default(), Config{
			DisableDefaultMiddlewares: true,
			RequestLogger: requestlogger.Config{
				Enabled: new(true), // even if Enabled is true
			},
		}).(*defaultRouter)

		zhtest.AssertFalse(t, r.shouldLogRequest())
	})

	t.Run("returns true when DisableDefaultMiddlewares is false and Enabled is nil", func(t *testing.T) {
		r := newRouterWithConfig(slog.Default(), Config{
			DisableDefaultMiddlewares: false,
			RequestLogger: requestlogger.Config{
				Enabled: nil,
			},
		}).(*defaultRouter)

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

func TestConfigHolderNil(t *testing.T) {
	var h *configHolder
	zhtest.AssertEqual(t, "", h.get().HTTP.Addr)
}
