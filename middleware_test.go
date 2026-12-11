package zerohttp

import (
	"net/http"
	"slices"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/internal/slogtest"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestDefaultMiddlewares(t *testing.T) {
	cfg := DefaultConfig()
	logger := slogtest.New().Logger()

	middlewares := DefaultMiddlewares(cfg, logger)

	zhtest.AssertEqual(t, len(middlewares), 5)

	for _, middleware := range middlewares {
		zhtest.AssertNotNil(t, middleware)
	}

	baseHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	var wrappedHandler http.Handler = baseHandler
	for _, middleware := range slices.Backward(middlewares) {
		wrappedHandler = middleware(wrappedHandler)
	}

	zhtest.AssertNotNil(t, wrappedHandler)

	req := zhtest.NewRequest(http.MethodGet, "/").Build()

	zhtest.AssertNoPanic(t, func() {
		w := zhtest.Serve(wrappedHandler, req)
		zhtest.AssertTrue(t, w.Code != 0)
	})
}

func TestDefaultMiddlewares_NilInputs(t *testing.T) {
	t.Run("nil logger", func(t *testing.T) {
		cfg := Config{}

		var middlewares []MiddlewareFunc
		zhtest.AssertNoPanic(t, func() {
			middlewares = DefaultMiddlewares(cfg, nil)
		})
		zhtest.AssertNotEmpty(t, middlewares)
	})
}
