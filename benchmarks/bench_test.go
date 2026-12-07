// Package benchmarks compares zerohttp against other Go HTTP frameworks on
// identical in-process workloads. It lives in its own module so the framework
// dependencies stay out of zerohttp's go.mod.
package benchmarks

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alexferl/zerohttp"
	"github.com/gin-gonic/gin"
	"github.com/go-chi/chi/v5"
	"github.com/gofiber/fiber/v3"
	"github.com/labstack/echo/v4"
	"github.com/valyala/fasthttp"
)

var (
	getBody  = []byte(`{"id":"123","name":"alex"}`)
	postIn   = []byte(`{"name":"alex"}`)
	postResp = []byte(`{"id":"123"}`)
)

type nopWriter struct{ h http.Header }

func newNopWriter() *nopWriter             { return &nopWriter{h: make(http.Header)} }
func (w *nopWriter) Header() http.Header   { return w.h }
func (w *nopWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *nopWriter) WriteHeader(int)       {}

// resetReader is a zero-allocation request body that can be rewound.
type resetReader struct {
	data []byte
	off  int
}

func (r *resetReader) Read(p []byte) (int, error) {
	if r.off >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.off:])
	r.off += n
	return n, nil
}
func (r *resetReader) Close() error { return nil }

func init() { gin.SetMode(gin.ReleaseMode) }

// ---- handlers -------------------------------------------------------------

func stdlibGet(w http.ResponseWriter, r *http.Request) {
	_ = r.PathValue("id")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(getBody)
}

func stdlibPost(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(postResp)
}

func noopHTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
}

func newStdlibGet(mw int) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /users/{id}", stdlibGet)
	var h http.Handler = mux
	for range mw {
		h = noopHTTP(h)
	}
	return h
}

func newStdlibPost(mw int) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /users", stdlibPost)
	var h http.Handler = mux
	for range mw {
		h = noopHTTP(h)
	}
	return h
}

func newZerohttpGet(mw int) http.Handler {
	r := zerohttp.NewRouter()
	for range mw {
		r.Use(noopHTTP)
	}
	r.GET("/users/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = zerohttp.Param(r, "id")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(getBody)
	}))
	return r
}

func newZerohttpPost(mw int) http.Handler {
	r := zerohttp.NewRouter()
	for range mw {
		r.Use(noopHTTP)
	}
	r.POST("/users", http.HandlerFunc(stdlibPost))
	return r
}

func newChiGet(mw int) http.Handler {
	r := chi.NewRouter()
	for range mw {
		r.Use(noopHTTP)
	}
	r.Get("/users/{id}", func(w http.ResponseWriter, r *http.Request) {
		_ = chi.URLParam(r, "id")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(getBody)
	})
	return r
}

func newChiPost(mw int) http.Handler {
	r := chi.NewRouter()
	for range mw {
		r.Use(noopHTTP)
	}
	r.Post("/users", stdlibPost)
	return r
}

func noopEcho(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error { return next(c) }
}

func newEchoGet(mw int) http.Handler {
	e := echo.New()
	for range mw {
		e.Use(noopEcho)
	}
	e.GET("/users/:id", func(c echo.Context) error {
		_ = c.Param("id")
		return c.Blob(http.StatusOK, "application/json", getBody)
	})
	return e
}

func newEchoPost(mw int) http.Handler {
	e := echo.New()
	for range mw {
		e.Use(noopEcho)
	}
	e.POST("/users", func(c echo.Context) error {
		var in struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(c.Request().Body).Decode(&in); err != nil {
			return err
		}
		return c.Blob(http.StatusCreated, "application/json", postResp)
	})
	return e
}

func noopGin(c *gin.Context) { c.Next() }

func newGinGet(mw int) http.Handler {
	r := gin.New()
	for range mw {
		r.Use(noopGin)
	}
	r.GET("/users/:id", func(c *gin.Context) {
		_ = c.Param("id")
		c.Data(http.StatusOK, "application/json", getBody)
	})
	return r
}

func newGinPost(mw int) http.Handler {
	r := gin.New()
	for range mw {
		r.Use(noopGin)
	}
	r.POST("/users", func(c *gin.Context) {
		var in struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(c.Request.Body).Decode(&in); err != nil {
			c.AbortWithError(http.StatusBadRequest, err)
			return
		}
		c.Data(http.StatusCreated, "application/json", postResp)
	})
	return r
}

func noopFiber(c fiber.Ctx) error { return c.Next() }

func newFiberGet(mw int) *fiber.App {
	app := fiber.New()
	for range mw {
		app.Use(noopFiber)
	}
	app.Get("/users/:id", func(c fiber.Ctx) error {
		_ = c.Params("id")
		c.Set("Content-Type", "application/json")
		return c.Status(http.StatusOK).Send(getBody)
	})
	return app
}

func newFiberPost(mw int) *fiber.App {
	app := fiber.New()
	for range mw {
		app.Use(noopFiber)
	}
	app.Post("/users", func(c fiber.Ctx) error {
		var in struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(c.Body(), &in); err != nil {
			return c.Status(http.StatusBadRequest).SendString(err.Error())
		}
		c.Set("Content-Type", "application/json")
		return c.Status(http.StatusCreated).Send(postResp)
	})
	return app
}

// ---- benchmarks -----------------------------------------------------------

func benchHTTP(b *testing.B, h http.Handler) {
	w := newNopWriter()
	req := httptest.NewRequest(http.MethodGet, "/users/123", nil)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		h.ServeHTTP(w, req)
	}
}

func benchHTTPPost(b *testing.B, h http.Handler) {
	w := newNopWriter()
	body := &resetReader{data: postIn}
	req := httptest.NewRequest(http.MethodPost, "/users", nil)
	req.Body = body
	req.ContentLength = int64(len(postIn))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		body.off = 0
		h.ServeHTTP(w, req)
	}
}

// benchFiber drives Fiber through its native fasthttp entrypoint. app.Test
// converts to and from net/http on every call, which measures the test
// adapter rather than Fiber.
func benchFiber(b *testing.B, app *fiber.App) {
	h := app.Handler()
	var req fasthttp.Request
	req.Header.SetMethod(fasthttp.MethodGet)
	req.SetRequestURI("http://example.com/users/123")
	var ctx fasthttp.RequestCtx
	ctx.Init(&req, nil, nil)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		ctx.Response.Reset()
		h(&ctx)
	}
}

func benchFiberPost(b *testing.B, app *fiber.App) {
	h := app.Handler()
	var req fasthttp.Request
	req.Header.SetMethod(fasthttp.MethodPost)
	req.Header.SetContentType("application/json")
	req.SetRequestURI("http://example.com/users")
	req.SetBody(postIn)
	var ctx fasthttp.RequestCtx
	ctx.Init(&req, nil, nil)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		ctx.Response.Reset()
		h(&ctx)
	}
}

func BenchmarkGetRouting(b *testing.B) {
	b.Run("Stdlib", func(b *testing.B) { benchHTTP(b, newStdlibGet(0)) })
	b.Run("Zerohttp", func(b *testing.B) { benchHTTP(b, newZerohttpGet(0)) })
	b.Run("Chi", func(b *testing.B) { benchHTTP(b, newChiGet(0)) })
	b.Run("Echo", func(b *testing.B) { benchHTTP(b, newEchoGet(0)) })
	b.Run("Gin", func(b *testing.B) { benchHTTP(b, newGinGet(0)) })
	b.Run("Fiber", func(b *testing.B) { benchFiber(b, newFiberGet(0)) })
}

func BenchmarkGetMiddleware3(b *testing.B) {
	b.Run("Stdlib", func(b *testing.B) { benchHTTP(b, newStdlibGet(3)) })
	b.Run("Zerohttp", func(b *testing.B) { benchHTTP(b, newZerohttpGet(3)) })
	b.Run("Chi", func(b *testing.B) { benchHTTP(b, newChiGet(3)) })
	b.Run("Echo", func(b *testing.B) { benchHTTP(b, newEchoGet(3)) })
	b.Run("Gin", func(b *testing.B) { benchHTTP(b, newGinGet(3)) })
	b.Run("Fiber", func(b *testing.B) { benchFiber(b, newFiberGet(3)) })
}

func BenchmarkPostJSON(b *testing.B) {
	b.Run("Stdlib", func(b *testing.B) { benchHTTPPost(b, newStdlibPost(0)) })
	b.Run("Zerohttp", func(b *testing.B) { benchHTTPPost(b, newZerohttpPost(0)) })
	b.Run("Chi", func(b *testing.B) { benchHTTPPost(b, newChiPost(0)) })
	b.Run("Echo", func(b *testing.B) { benchHTTPPost(b, newEchoPost(0)) })
	b.Run("Gin", func(b *testing.B) { benchHTTPPost(b, newGinPost(0)) })
	b.Run("Fiber", func(b *testing.B) { benchFiberPost(b, newFiberPost(0)) })
}
