package zerohttp

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestRouter_GroupNotFoundPanics(t *testing.T) {
	router := NewRouter()

	zhtest.AssertPanicContains(t, func() {
		router.Group(func(g Router) {
			g.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
			}))
		})
	}, "zerohttp: NotFound must be called on the root router, not a group")
}

func TestRouter_GroupMethodNotAllowedPanics(t *testing.T) {
	router := NewRouter()

	zhtest.AssertPanicContains(t, func() {
		router.Group(func(g Router) {
			g.MethodNotAllowed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusMethodNotAllowed)
			}))
		})
	}, "zerohttp: MethodNotAllowed must be called on the root router, not a group")
}

func TestRouter_UseAfterRoutePanics(t *testing.T) {
	router := NewRouter()
	router.GET("/", testHandler("root"))

	zhtest.AssertPanicContains(t, func() {
		router.Use(noopMiddleware)
	}, "zerohttp: Use must be called before registering routes")
}

func TestRouter_UseAfterGroupRoutePanics(t *testing.T) {
	router := NewRouter()
	router.Group(func(g Router) {
		g.GET("/group", testHandler("group"))
	})

	zhtest.AssertPanicContains(t, func() {
		router.Use(noopMiddleware)
	}, "zerohttp: Use must be called before registering routes")
}

func TestRouter_GroupUseAfterRoutePanics(t *testing.T) {
	router := NewRouter()

	var group Router
	router.Group(func(g Router) {
		group = g
		g.GET("/group", testHandler("group"))
	})

	zhtest.AssertPanicContains(t, func() {
		group.Use(noopMiddleware)
	}, "zerohttp: Use must be called before registering routes")
}

func TestRouter_GroupUseAfterNestedRoutePanics(t *testing.T) {
	router := NewRouter()

	var group Router
	router.Group(func(g Router) {
		group = g
		g.Group(func(nested Router) {
			nested.GET("/nested", testHandler("nested"))
		})
	})

	zhtest.AssertPanicContains(t, func() {
		group.Use(noopMiddleware)
	}, "zerohttp: Use must be called before registering routes")
}

func TestRouter_GroupUseAfterParentRoute(t *testing.T) {
	router := NewRouter()
	router.GET("/root", testHandler("root"))

	var group Router
	router.Group(func(g Router) {
		group = g
	})

	group.Use(headerMiddleware("X-Group", "yes"))
	group.GET("/group", testHandler("group"))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/group", nil))
	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertEqual(t, "yes", rec.Header().Get("X-Group"))

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/root", nil))
	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertEmpty(t, rec.Header().Get("X-Group"))
}

func TestRouter_UseAfterGroupCreationAppliesToLaterGroupRoutes(t *testing.T) {
	router := NewRouter()

	var group Router
	router.Group(func(g Router) {
		group = g
	})

	// The group reads its parent chain live, so middleware added before the
	// group registers routes applies to those routes.
	router.Use(headerMiddleware("X-Root", "yes"))
	group.GET("/group", testHandler("group"))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/group", nil))
	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertEqual(t, "yes", rec.Header().Get("X-Root"))
}

func TestRouter_GroupCannotHijackCatchAll(t *testing.T) {
	router := NewRouter()
	router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("root-404"))
	}))

	var group Router
	router.Group(func(g Router) {
		group = g
		g.Use(headerMiddleware("X-Group", "yes"))
	})

	// Serving through a group first finalizes the shared catch-all. It must
	// use the root's handlers and chain, not the group's.
	rec := httptest.NewRecorder()
	group.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertEqual(t, "root-404", rec.Body.String())
	zhtest.AssertEmpty(t, rec.Header().Get("X-Group"))

	router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("root-404-updated"))
	}))

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertEqual(t, "root-404-updated", rec.Body.String())
}
