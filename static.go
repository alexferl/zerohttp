package zerohttp

import (
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/etag"
)

// StaticConfig configures Static and StaticDir.
type StaticConfig struct {
	// Fallback serves index.html for requests that do not resolve to a file,
	// which is useful for a single-page application. Existing files are still
	// served, and paths under APIPrefixes never receive the fallback.
	// Default: false
	Fallback bool

	// APIPrefixes are path prefixes that never receive the SPA fallback.
	// A prefix matches by path segment, so "/api/" excludes "/api",
	// "/api/", and "/api/users" but not "/apix". Existing files under a
	// prefix are still served.
	// Default: nil
	APIPrefixes []string
}

// Files serves files from fsys at the specified prefix. dir selects a
// subdirectory within fsys; an empty dir or "." serves the filesystem root.
// Files are served with file-based ETags and range support.
//
// Directory listings are disabled unless Config.StaticDirectoryListings is
// enabled. A directory request without an index.html returns the router's
// NotFound handler.
func (r *defaultRouter) Files(prefix string, fsys fs.FS, dir string) {
	sub, err := subFS(fsys, dir)
	if err != nil {
		panic(fmt.Errorf("failed to create sub-filesystem: %w", err))
	}

	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}

	handler := r.newStaticHandler(staticHandlerConfig{
		fsys:          sub,
		stripPrefix:   prefix,
		allowListings: true,
	})

	chain := r.fullChain()
	r.trackRoute(http.MethodGet, prefix+"{path...}", chain, handler)
	r.match.add("GET "+prefix, prefix+"{path...}")
	r.mux.Handle("GET "+prefix, applyMiddleware(handler, chain))
}

// FilesDir serves files from an on-disk directory at the specified prefix.
// Files are served with file-based ETags and range support.
//
// Directory listings are disabled unless Config.StaticDirectoryListings is
// enabled. A directory request without an index.html returns the router's
// NotFound handler.
//
// The directory is opened with os.Root on every request, so symbolic links
// that resolve outside dir are not followed.
func (r *defaultRouter) FilesDir(prefix, dir string) {
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}

	handler := r.newStaticHandler(staticHandlerConfig{
		rootDir:       dir,
		stripPrefix:   prefix,
		allowListings: true,
	})

	chain := r.fullChain()
	r.trackRoute(http.MethodGet, prefix+"{path...}", chain, handler)
	r.match.add("GET "+prefix, prefix+"{path...}")
	r.mux.Handle("GET "+prefix, applyMiddleware(handler, chain))
}

// Static serves a single-page application from fsys at the root. dir selects
// a subdirectory within fsys; an empty dir or "." serves the filesystem root.
//
// Existing files are served first, including files under an APIPrefix. For a
// directory, its index.html is served when present. If no file or index
// matches, a path under an APIPrefix returns the NotFound handler, and other
// paths serve index.html when Fallback is true.
//
// Directory listings are never served by Static. Files are served with
// file-based ETags and range support. The Cache-Control header for responses
// served by the static handler can be set with Config.StaticCacheControl.
func (r *defaultRouter) Static(fsys fs.FS, dir string, cfg StaticConfig) {
	sub, err := subFS(fsys, dir)
	if err != nil {
		panic(fmt.Errorf("failed to create sub-filesystem: %w", err))
	}

	handler := r.newStaticHandler(staticHandlerConfig{
		fsys:        sub,
		fallback:    cfg.Fallback,
		apiPrefixes: slices.Clone(cfg.APIPrefixes),
	})

	r.checkAndMarkRoot("Static()", handler)

	chain := r.fullChain()
	r.trackRoute(http.MethodGet, "/{path...}", chain, handler)
	r.match.add("GET /{$}", "/")
	r.mux.Handle("GET /{$}", applyMiddleware(handler, chain))
	r.match.add("GET /{path...}", "/{path...}")
	r.mux.Handle("GET /{path...}", applyMiddleware(handler, chain))
}

// StaticDir serves a single-page application from an on-disk directory at the
// root. Existing files and directory indexes are served first. If no file or
// index matches, a path under an APIPrefix returns the NotFound handler, and
// other paths serve index.html when Fallback is true.
//
// Directory listings are never served by StaticDir. Files are served with
// file-based ETags and range support. The directory is opened with os.Root on
// every request, so symbolic links that resolve outside dir are not followed.
func (r *defaultRouter) StaticDir(dir string, cfg StaticConfig) {
	handler := r.newStaticHandler(staticHandlerConfig{
		rootDir:     dir,
		fallback:    cfg.Fallback,
		apiPrefixes: slices.Clone(cfg.APIPrefixes),
	})

	r.checkAndMarkRoot("StaticDir()", handler)

	chain := r.fullChain()
	r.trackRoute(http.MethodGet, "/{path...}", chain, handler)
	r.match.add("GET /{$}", "/")
	r.mux.Handle("GET /{$}", applyMiddleware(handler, chain))
	r.match.add("GET /{path...}", "/{path...}")
	r.mux.Handle("GET /{path...}", applyMiddleware(handler, chain))
}

// subFS returns fsys itself for the root, or a subdirectory of it.
func subFS(fsys fs.FS, dir string) (fs.FS, error) {
	if dir == "" || dir == "." {
		return fsys, nil
	}
	return fs.Sub(fsys, dir)
}

// staticHandlerConfig configures a staticHandler.
type staticHandlerConfig struct {
	fsys          fs.FS
	rootDir       string
	stripPrefix   string
	fallback      bool
	apiPrefixes   []string
	allowListings bool
}

// staticHandler serves static files with file-based ETags, range support,
// index resolution, and optional SPA fallback. It opens each served file once.
type staticHandler struct {
	fsys          fs.FS
	rootDir       string
	openRoot      bool
	stripPrefix   string
	fallback      bool
	apiPrefixes   []string
	allowListings bool

	cacheControl func(string, bool) string
	notFound     func(http.ResponseWriter, *http.Request)
	etags        *staticETagCache
}

func (r *defaultRouter) newStaticHandler(cfg staticHandlerConfig) *staticHandler {
	return &staticHandler{
		fsys:          cfg.fsys,
		rootDir:       cfg.rootDir,
		openRoot:      cfg.rootDir != "" || cfg.fsys == nil,
		stripPrefix:   cfg.stripPrefix,
		fallback:      cfg.fallback,
		apiPrefixes:   cfg.apiPrefixes,
		allowListings: cfg.allowListings && r.staticDirectoryListings(),
		cacheControl:  r.staticCacheControl(),
		notFound:      r.serveNotFound,
		etags:         newStaticETagCache(),
	}
}

// staticCacheControl snapshots the router's cache policy at registration time,
// so requests do not copy the whole Config.
func (r *defaultRouter) staticCacheControl() func(string, bool) string {
	return r.config.get().StaticCacheControl
}

// staticDirectoryListings snapshots the router's directory listing policy.
func (r *defaultRouter) staticDirectoryListings() bool {
	return r.config.get().StaticDirectoryListings
}

func (h *staticHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	fsys := h.fsys
	if h.openRoot {
		root, err := os.OpenRoot(h.rootDir)
		if err != nil {
			h.serveRootError(w, r, err)
			return
		}
		defer func() { _ = root.Close() }()
		fsys = root.FS()
	}
	h.serveFS(w, r, fsys)
}

// requestPath returns the path relative to the served prefix, always starting
// with "/". The request itself is not modified, so NotFound sees the public path.
func (h *staticHandler) requestPath(r *http.Request) string {
	p := r.URL.Path
	if h.stripPrefix != "" {
		p = strings.TrimPrefix(p, h.stripPrefix)
	}
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		return "/" + p
	}
	return p
}

func (h *staticHandler) serveFS(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	requestPath := h.requestPath(r)
	name := staticName(requestPath)

	file, err := fsys.Open(name)
	if err != nil {
		h.serveOpenError(w, r, fsys, err)
		return
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	if info.IsDir() {
		_ = file.Close()
		h.serveDir(w, r, fsys, name)
		return
	}

	if isIndexHTMLPath(name) {
		_ = file.Close()
		staticRedirect(w, r, "./")
		return
	}

	defer func() { _ = file.Close() }()
	h.serveFile(w, r, name, info, file, false)
}

// serveDir serves a directory request: redirect missing trailing slashes,
// prefer the directory's index.html, and otherwise apply listings or fallback.
func (h *staticHandler) serveDir(w http.ResponseWriter, r *http.Request, fsys fs.FS, name string) {
	if !strings.HasSuffix(r.URL.Path, "/") {
		staticRedirect(w, r, r.URL.Path+"/")
		return
	}

	indexName := "index.html"
	if name != "." {
		indexName = path.Join(name, "index.html")
	}

	indexFile, err := fsys.Open(indexName)
	if err != nil {
		if !isStaticMissingError(err) {
			h.serveOpenError(w, r, fsys, err)
			return
		}
		h.serveNoIndex(w, r, fsys)
		return
	}

	indexInfo, err := indexFile.Stat()
	if err != nil {
		_ = indexFile.Close()
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	if indexInfo.IsDir() {
		_ = indexFile.Close()
		h.serveNoIndex(w, r, fsys)
		return
	}

	defer func() { _ = indexFile.Close() }()
	h.serveFile(w, r, indexName, indexInfo, indexFile, false)
}

// serveNoIndex handles a directory without an index.html.
func (h *staticHandler) serveNoIndex(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	if h.allowListings {
		h.serveListing(w, r, fsys)
		return
	}
	if h.fallback && !h.hasAPIPrefix(h.requestPath(r)) {
		h.serveFallback(w, r, fsys)
		return
	}
	h.notFound(w, r)
}

// serveListing delegates directory listing rendering to http.FileServer.
// Listings are opt-in and are only available to Files and FilesDir.
func (h *staticHandler) serveListing(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	req := *r
	urlCopy := *r.URL
	urlCopy.Path = h.requestPath(r)
	urlCopy.RawPath = ""
	req.URL = &urlCopy
	http.FileServer(http.FS(fsys)).ServeHTTP(w, &req)
}

// serveFallback serves index.html for a client-side route.
func (h *staticHandler) serveFallback(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	file, err := fsys.Open("index.html")
	if err != nil {
		if isStaticMissingError(err) {
			h.notFound(w, r)
		} else if errors.Is(err, fs.ErrPermission) {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		} else {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		}
		return
	}
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		_ = file.Close()
		h.notFound(w, r)
		return
	}
	defer func() { _ = file.Close() }()
	h.serveFile(w, r, "index.html", info, file, true)
}

// serveOpenError handles an error opening a path within a working filesystem.
// Missing paths and symlink escapes follow the fallback or NotFound rules;
// permission errors are forbidden and unexpected errors are internal errors.
func (h *staticHandler) serveOpenError(w http.ResponseWriter, r *http.Request, fsys fs.FS, err error) {
	switch {
	case isStaticMissingError(err):
		if h.fallback && !h.hasAPIPrefix(h.requestPath(r)) {
			h.serveFallback(w, r, fsys)
			return
		}
		h.notFound(w, r)
	case errors.Is(err, fs.ErrPermission):
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
	default:
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
	}
}

// serveRootError handles a failure to open the on-disk root. There is no
// filesystem to fall back to, so all missing roots use the NotFound handler.
func (h *staticHandler) serveRootError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case isStaticMissingError(err):
		h.notFound(w, r)
	case errors.Is(err, fs.ErrPermission):
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
	default:
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
	}
}

// serveFile sets ETag and Cache-Control, then lets ServeContent handle ranges,
// conditional requests, HEAD, content type, and size.
func (h *staticHandler) serveFile(w http.ResponseWriter, r *http.Request, name string, info fs.FileInfo, file fs.File, fallback bool) {
	content, err := staticContent(file)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	if tag := h.etags.get(name, info, content); tag != "" {
		w.Header().Set(httpx.HeaderETag, tag)
	}
	setStaticCacheControl(w, h.cacheControl, name, fallback)
	http.ServeContent(w, r, name, info.ModTime(), content)
}

// staticContent returns the file as an io.ReadSeeker. Files that cannot seek
// are read into memory so ServeContent can still handle conditional and range
// requests.
func staticContent(file fs.File) (io.ReadSeeker, error) {
	if rs, ok := file.(io.ReadSeeker); ok {
		return rs, nil
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(data), nil
}

// staticName converts a request path to a clean name within the filesystem.
// path.Clean removes traversal segments; there is no need to reject ".."
// substrings in legitimate file names.
func staticName(requestPath string) string {
	name := strings.TrimPrefix(path.Clean("/"+requestPath), "/")
	if name == "" {
		return "."
	}
	return name
}

// hasAPIPrefix reports whether the request path is under a configured prefix.
func (h *staticHandler) hasAPIPrefix(requestPath string) bool {
	clean := path.Clean("/" + requestPath)
	for _, prefix := range h.apiPrefixes {
		if hasPathPrefix(clean, prefix) {
			return true
		}
	}
	return false
}

// staticRedirect redirects to location, preserving the query string.
func staticRedirect(w http.ResponseWriter, r *http.Request, location string) {
	if r.URL.RawQuery != "" {
		location += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, location, http.StatusMovedPermanently)
}

// isStaticMissingError reports whether err means the path is absent or escapes
// the served root. Escapes are treated like missing paths so the SPA fallback
// can take over without exposing the target.
func isStaticMissingError(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || isRootEscapeError(err)
}

// isRootEscapeError reports whether err is the os.Root error returned when a
// path or symlink resolves outside the root. os.Root does not export the
// error value, so match its documented message.
func isRootEscapeError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "path escapes from parent")
}

// isIndexHTMLPath reports whether name points directly at an index.html file.
// http.FileServer redirects those requests to "./" instead of serving the file,
// so cache metadata must not be attached to the redirect.
func isIndexHTMLPath(name string) bool {
	return name == "index.html" || strings.HasSuffix(name, "/index.html")
}

// staticETagCache caches ETags for files that cannot be identified by
// modification time, such as files in an embed.FS. Those files have a zero
// modification time, so the ETag is derived from their content.
type staticETagCache struct {
	m sync.Map
}

func newStaticETagCache() *staticETagCache {
	return &staticETagCache{}
}

// get returns the ETag for a file. content must be positioned at the start and
// is left at the start after hashing.
func (c *staticETagCache) get(name string, info fs.FileInfo, content io.ReadSeeker) string {
	if modTime := info.ModTime(); !modTime.IsZero() {
		return etag.GenerateFromFile(modTime.Unix(), info.Size(), false)
	}

	key := name + ":" + strconv.FormatInt(info.Size(), 10)
	if cached, ok := c.m.Load(key); ok {
		return cached.(string)
	}

	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return ""
	}
	h := fnv.New64a()
	if _, err := io.Copy(h, content); err != nil {
		return ""
	}
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return ""
	}

	tag := `"` + strconv.FormatUint(h.Sum64(), 16) + `"`
	c.m.Store(key, tag)
	return tag
}

// setStaticCacheControl applies the configured Cache-Control value before the
// file is served. ServeContent may still answer with 304 Not Modified or 416
// Range Not Satisfiable, so the value is not limited to 200 OK responses.
func setStaticCacheControl(w http.ResponseWriter, cacheControl func(string, bool) string, name string, fallback bool) {
	if cacheControl == nil {
		return
	}
	if value := cacheControl(name, fallback); value != "" {
		w.Header().Set(httpx.HeaderCacheControl, value)
	}
}

// hasPathPrefix reports whether p is prefix itself or is under prefix,
// treating prefix as a path segment rather than a raw string prefix. A
// trailing slash on prefix is ignored, so "/api/" matches "/api" and
// "/api/notes" but not "/apix".
func hasPathPrefix(p, prefix string) bool {
	if prefix == "" {
		return false
	}
	if prefix == "/" {
		return true
	}
	prefix = strings.TrimSuffix(prefix, "/")
	return p == prefix || strings.HasPrefix(p, prefix+"/")
}
