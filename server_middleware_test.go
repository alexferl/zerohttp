package zerohttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestApplyServerMiddlewareOrder(t *testing.T) {
	var order []string

	mw := func(name string) MiddlewareFunc {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}

	handler := applyServerMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "handler")
	}), []MiddlewareFunc{mw("first"), mw("second")})

	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertTrue(t, slices.Equal([]string{"first", "second", "handler"}, order))
}

func TestServerPre_RunsBeforeRouting(t *testing.T) {
	called := false

	app := New()
	app.Pre(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			if r.URL.Path == "/old" {
				r.URL.Path = "/new"
			}
			next.ServeHTTP(w, r)
		})
	})

	app.GET("/new", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))

	zhtest.AssertNotNil(t, app.server)

	rec := httptest.NewRecorder()
	app.server.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/old", nil))

	zhtest.AssertTrue(t, called)
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "ok", rec.Body.String())
}

func TestServerServeHTTP_AppliesPreMiddleware(t *testing.T) {
	app := New()
	app.Pre(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/old" {
				r.URL.Path = "/new"
			}
			next.ServeHTTP(w, r)
		})
	})

	app.GET("/new", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/old", nil))

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "ok", rec.Body.String())
}

func TestServerHandler_AppliesPreMiddleware(t *testing.T) {
	app := New()
	app.Pre(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Server-Middleware", "true")
			next.ServeHTTP(w, r)
		})
	})

	app.GET("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertEqual(t, "true", rec.Header().Get("X-Server-Middleware"))
}

func TestPreMiddleware_DefaultsRunForRejections(t *testing.T) {
	app := New()
	app.Pre(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("rejected"))
		})
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/anything", nil))

	zhtest.AssertEqual(t, http.StatusBadRequest, rec.Code)
	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderXRequestId))
	zhtest.AssertEqual(t, "nosniff", rec.Header().Get(httpx.HeaderXContentTypeOptions))
}

func TestServerDefaultsRunForNotFound(t *testing.T) {
	app := New()

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))

	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderXRequestId))
	zhtest.AssertEqual(t, "nosniff", rec.Header().Get(httpx.HeaderXContentTypeOptions))
}

func TestServerStart_AppliesServerDefaults(t *testing.T) {
	app, _ := testServerWithListener(t, Config{})

	go func() {
		_ = app.Start(context.Background())
	}()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = app.Shutdown(ctx)
	})

	// Start assigns the handler before it blocks serving; wait for it.
	deadline := time.Now().Add(2 * time.Second)
	var handler http.Handler
	for time.Now().Before(deadline) {
		app.mu.RLock()
		handler = app.server.Handler
		app.mu.RUnlock()
		if handler != nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	zhtest.AssertNotNil(t, handler)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))

	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderXRequestId))
	zhtest.AssertEqual(t, "nosniff", rec.Header().Get(httpx.HeaderXContentTypeOptions))
}

func TestServerPre_AppliesToRegisteredRoutes(t *testing.T) {
	app := New()
	app.GET("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	app.Pre(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Pre", "true")
			next.ServeHTTP(w, r)
		})
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertEqual(t, "true", rec.Header().Get("X-Pre"))
}

func TestServerPre_UpdatesRouteMiddlewareIntrospection(t *testing.T) {
	app := New()
	app.GET("/hello", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	before := len(app.RouteMiddleware(http.MethodGet, "/hello"))
	app.Pre(func(next http.Handler) http.Handler { return next })

	zhtest.AssertEqual(t, before+1, len(app.RouteMiddleware(http.MethodGet, "/hello")))
}

func TestServerPre_AfterStartPanics(t *testing.T) {
	app := New()
	app.mu.Lock()
	app.state = stateStarting
	app.mu.Unlock()

	zhtest.AssertPanicContains(t, func() {
		app.Pre(func(next http.Handler) http.Handler { return next })
	}, "zerohttp: Pre must be called before the server starts")
}

func TestRoutes_MiddlewareCountIncludesServerDefaults(t *testing.T) {
	app := New()
	app.GET("/hello", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	want := len(app.RouteMiddleware(http.MethodGet, "/hello"))

	var found bool
	for _, route := range app.Routes() {
		if route.Method == http.MethodGet && route.Pattern == "/hello" {
			found = true
			zhtest.AssertEqual(t, want, route.Middleware)
		}
	}
	zhtest.AssertTrue(t, found)
}
