package zerohttp

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func writeStaticFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	zhtest.AssertNoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	zhtest.AssertNoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func staticTestRouter(t *testing.T, dir string, cfg StaticConfig) Router {
	t.Helper()
	router := NewRouter()
	router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("custom-404"))
	}))
	router.StaticDir(dir, cfg)
	return router
}

func getStatic(t *testing.T, router Router, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestRouter_StaticIndexAndFallback(t *testing.T) {
	dir := t.TempDir()
	writeStaticFile(t, dir, "index.html", "root index")
	writeStaticFile(t, dir, "app.js", "app")
	writeStaticFile(t, dir, "docs/index.html", "docs index")
	writeStaticFile(t, dir, "api/index.html", "api index")
	writeStaticFile(t, dir, "api/data.txt", "api data")
	writeStaticFile(t, dir, "foo..bar.txt", "dots")
	zhtest.AssertNoError(t, os.MkdirAll(filepath.Join(dir, "empty"), 0o755))

	tests := []struct {
		name       string
		cfg        StaticConfig
		target     string
		wantStatus int
		wantBody   string
		wantLoc    string
	}{
		{
			name: "root index without fallback", target: "/",
			wantStatus: http.StatusOK, wantBody: "root index",
		},
		{
			name: "root index with fallback", cfg: StaticConfig{Fallback: true}, target: "/",
			wantStatus: http.StatusOK, wantBody: "root index",
		},
		{
			name: "nested index without fallback", target: "/docs/",
			wantStatus: http.StatusOK, wantBody: "docs index",
		},
		{
			name: "nested index with fallback", cfg: StaticConfig{Fallback: true}, target: "/docs/",
			wantStatus: http.StatusOK, wantBody: "docs index",
		},
		{
			name: "nested directory redirect", target: "/docs",
			wantStatus: http.StatusMovedPermanently, wantLoc: "/docs/",
		},
		{
			name: "nested directory redirect with fallback", cfg: StaticConfig{Fallback: true}, target: "/docs",
			wantStatus: http.StatusMovedPermanently, wantLoc: "/docs/",
		},
		{
			name: "fallback for client route", cfg: StaticConfig{Fallback: true}, target: "/client/route",
			wantStatus: http.StatusOK, wantBody: "root index",
		},
		{
			name: "missing without fallback", target: "/client/route",
			wantStatus: http.StatusNotFound, wantBody: "custom-404",
		},
		{
			name: "empty directory without fallback", target: "/empty/",
			wantStatus: http.StatusNotFound, wantBody: "custom-404",
		},
		{
			name: "empty directory with fallback", cfg: StaticConfig{Fallback: true}, target: "/empty/",
			wantStatus: http.StatusOK, wantBody: "root index",
		},
		{
			name: "legitimate dots in filename", target: "/foo..bar.txt",
			wantStatus: http.StatusOK, wantBody: "dots",
		},
		{
			name:   "existing file under API prefix",
			cfg:    StaticConfig{Fallback: true, APIPrefixes: []string{"/api/"}},
			target: "/api/data.txt", wantStatus: http.StatusOK, wantBody: "api data",
		},
		{
			name:   "directory index under API prefix",
			cfg:    StaticConfig{Fallback: true, APIPrefixes: []string{"/api/"}},
			target: "/api/", wantStatus: http.StatusOK, wantBody: "api index",
		},
		{
			name:   "missing path under API prefix",
			cfg:    StaticConfig{Fallback: true, APIPrefixes: []string{"/api/"}},
			target: "/api/missing", wantStatus: http.StatusNotFound, wantBody: "custom-404",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := staticTestRouter(t, dir, tt.cfg)
			rec := getStatic(t, router, tt.target)
			zhtest.AssertEqual(t, tt.wantStatus, rec.Code)
			if tt.wantBody != "" {
				zhtest.AssertEqual(t, tt.wantBody, rec.Body.String())
			}
			if tt.wantLoc != "" {
				zhtest.AssertEqual(t, tt.wantLoc, rec.Header().Get("Location"))
			}
		})
	}
}

func TestRouter_FilesMissingUsesNotFound(t *testing.T) {
	router := NewRouter()
	router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("files-404:" + r.URL.Path))
	}))
	router.Files("/static/", testFilesFS, "testdata/files")
	router.FilesDir("/files/", "testdata/files")

	for _, target := range []string{
		"/static/missing.txt",
		"/files/missing.txt",
		"/static/listing/",
		"/files/listing/",
	} {
		rec := getStatic(t, router, target)
		zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
		zhtest.AssertEqual(t, "files-404:"+target, rec.Body.String())
	}
}

func TestRouter_StaticConfigPrefixesCloned(t *testing.T) {
	dir := t.TempDir()
	writeStaticFile(t, dir, "index.html", "root index")

	prefixes := []string{"/api/"}
	router := staticTestRouter(t, dir, StaticConfig{Fallback: true, APIPrefixes: prefixes})
	prefixes[0] = "/other/"

	rec := getStatic(t, router, "/api/missing")
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertEqual(t, "custom-404", rec.Body.String())
}

func TestRouter_FilesIndexResolution(t *testing.T) {
	router := NewRouter()
	router.Files("/static/", testFilesFS, "testdata/files")

	rec := getStatic(t, router, "/static/")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).BodyContains("files index")

	rec = getStatic(t, router, "/static/docs/")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).BodyContains("docs index")

	rec = getStatic(t, router, "/static/index.html")
	zhtest.AssertEqual(t, http.StatusMovedPermanently, rec.Code)
}

func TestRouter_StaticLegitimateDotsInFilesDir(t *testing.T) {
	dir := t.TempDir()
	writeStaticFile(t, dir, "foo..bar.txt", "dots")

	router := NewRouter()
	router.FilesDir("/files/", dir)

	rec := getStatic(t, router, "/files/foo..bar.txt")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("dots")
}

func TestRouter_StaticDirectoryListingsIgnored(t *testing.T) {
	dir := t.TempDir()
	zhtest.AssertNoError(t, os.MkdirAll(filepath.Join(dir, "empty"), 0o755))
	writeStaticFile(t, dir, "empty/child.txt", "child")

	cfg := DefaultConfig()
	cfg.StaticDirectoryListings = true
	router := newRouterWithConfig(nil, cfg)
	router.StaticDir(dir, StaticConfig{})

	rec := getStatic(t, router, "/empty/")
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertNotContains(t, rec.Body.String(), "child.txt")
}

// countingFS records how many times the handler opens the filesystem.
type countingFS struct {
	fsys  fs.FS
	opens atomic.Int64
}

func (f *countingFS) Open(name string) (fs.File, error) {
	f.opens.Add(1)
	return f.fsys.Open(name)
}

func TestRouter_StaticOpensFileOnce(t *testing.T) {
	filesystem := &countingFS{fsys: fstest.MapFS{
		"app.js": &fstest.MapFile{Data: []byte("console.log('app')")},
	}}

	router := NewRouter()
	router.Static(filesystem, "", StaticConfig{})

	rec := getStatic(t, router, "/app.js")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("console.log('app')")
	zhtest.AssertEqual(t, int64(1), filesystem.opens.Load())

	rec = getStatic(t, router, "/app.js")
	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertEqual(t, int64(2), filesystem.opens.Load())
}
