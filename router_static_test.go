package zerohttp

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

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
		cfg := DefaultConfig
		cfg.StaticDirectoryListings = true
		router := newRouterWithConfig(slog.Default(), cfg)
		router.Files("/static/", testFilesFS, "testdata/files")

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

		cfg := DefaultConfig
		cfg.StaticDirectoryListings = true
		router := newRouterWithConfig(slog.Default(), cfg)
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

func TestRouter_StaticCacheControl(t *testing.T) {
	router := newRouterWithConfig(slog.Default(), Config{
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
	router := newRouterWithConfig(slog.Default(), Config{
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

func TestRouter_StaticCacheControlBeforeGroupRegistration(t *testing.T) {
	router := newRouterWithConfig(slog.Default(), Config{
		StaticCacheControl: func(string, bool) string { return "max-age=60" },
	})
	router.Group(func(g Router) {
		g.Static(testStaticFS, "testdata/static", true)
	})

	req := httptest.NewRequest(http.MethodGet, "/app.js", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertEqual(t, "max-age=60", w.Header().Get(httpx.HeaderCacheControl))
}

func TestRouter_StaticCacheControlDirectoryIndex(t *testing.T) {
	router := newRouterWithConfig(slog.Default(), Config{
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

func (statErrorFile) Read([]byte) (int, error) { return 0, io.EOF }

func (statErrorFile) Close() error { return nil }

type statErrorFS struct{}

func (statErrorFS) Open(string) (fs.File, error) { return statErrorFile{}, nil }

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
