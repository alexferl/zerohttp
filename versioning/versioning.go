// Package versioning provides API version negotiation middleware.
//
// Versions are registered as path prefixes. A request whose path does not
// include a version selects one from the API-Version header or, when
// configured, from a vendor media type in the Accept header. Path versions
// always win, followed by the header, then Accept, then the current version.
//
// The middleware must run before routing, so install it with app.Pre:
//
//	v := versioning.New(versioning.Config{
//	    Current: "v2",
//	    Versions: []versioning.Version{{Name: "v1"}, {Name: "v2"}},
//	})
//
//	app := zh.New()
//	app.Pre(v.Middleware())
//
//	v1 := v.Group(app, "v1")
//	v1.GET("/users", listUsersV1)
//
//	v2 := v.Group(app, "v2")
//	v2.GET("/users", listUsersV2)
//
// Path negotiation rewrites the request path before routing. The public path
// is preserved for logging and signing middleware through [OriginalPath].
// Redirect Location headers are rewritten back to the public path.
//
// Header negotiation adds Vary: API-Version. Media type negotiation adds
// Vary: Accept and rewrites JSON responses that carry a body to the negotiated
// vendor media type, preserving parameters such as charset. Informational
// responses, 204, 205, and 304 are left unchanged. Problem Details responses
// keep their application/problem+json content type.
//
// Negotiation failures use Problem Details, or Config.ErrorHandler when set.
// An unsupported API-Version header returns 400 Bad Request, an unsupported
// vendor media type returns 406 Not Acceptable, and a retired version returns
// 410 Gone.
//
// Deprecated versions get Deprecation, Sunset, and Link headers, plus an
// optional successor-version link, on every response for the version,
// including 404, 405, and auto-generated OPTIONS responses. Retired versions
// return 410 Gone.
//
// Unversioned endpoints such as health checks, metrics, or OpenAPI documents
// can bypass negotiation with Config.ExcludedPaths.
package versioning

import (
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/negotiate"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/status"
	"go.zerohttp.dev/zerohttp/v2/middleware/deprecation"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// DefaultHeader is the request header used to negotiate a version when the
// path does not already contain one.
const DefaultHeader = "API-Version"

// versionPlaceholder is replaced with a version name in Config.MediaType.
const versionPlaceholder = "{version}"

// maxVersionNameLength bounds a normalized version name. The name becomes a
// path segment and part of a vendor media type.
const maxVersionNameLength = 64

// versionNamePattern matches a normalized version name: a leading "v",
// followed by letters, digits, dots, hyphens, or underscores. This keeps the
// name safe as a path segment and as a media type token.
var versionNamePattern = regexp.MustCompile(`^v[0-9a-z][0-9a-z._-]*$`)

// Deprecation describes when a version was deprecated and when it will be
// removed. It maps to the deprecation middleware.
type Deprecation struct {
	// Since is when the version was deprecated. A zero value omits the
	// Deprecation header.
	Since time.Time

	// Sunset is when the version will be removed. A zero value omits the
	// Sunset header.
	Sunset time.Time

	// Link is an optional URL with migration information.
	Link string
}

// IsZero reports whether no deprecation metadata is set.
func (d Deprecation) IsZero() bool {
	return d.Since.IsZero() && d.Sunset.IsZero() && d.Link == ""
}

// Version describes one API version.
type Version struct {
	// Name is the version path segment, for example "v1" or "v2".
	//
	// Names are normalized to lower case, and a leading "v" is added when it
	// is missing. The normalized name must be at most 64 characters and may
	// contain only letters, digits, dots, hyphens, and underscores after the
	// leading "v" (for example "v1", "v2", or "v1.2-beta"). New panics on an
	// invalid name.
	Name string

	// Deprecation adds deprecation headers to routes in this version.
	Deprecation Deprecation

	// Retired makes the version return 410 Gone. Routes may still be
	// registered, but they are not reachable.
	Retired bool

	// Successor is an optional URL or path to the replacement version. When
	// set, responses and 410 errors include a successor-version Link header.
	Successor string
}

// Config configures version negotiation.
type Config struct {
	// Current is the version used when the request does not select one.
	// It must be present in Versions.
	Current string

	// Versions are the registered API versions.
	Versions []Version

	// Header is the request header used for negotiation.
	// Default: "API-Version"
	Header string

	// DisableHeader disables API-Version negotiation. Use this when only
	// path or media type negotiation is wanted.
	// Default: false
	DisableHeader bool

	// MediaType is an optional vendor media type template used for Accept
	// negotiation. It must contain exactly one {version} placeholder and no
	// parameters.
	//
	// Example: "application/vnd.example.{version}+json"
	//
	// Default: "" (media type negotiation disabled)
	MediaType string

	// ErrorHandler handles version negotiation failures. It replaces the
	// default Problem Details response, which lets callers log, count, or
	// render failures themselves.
	// Default: nil (renders a Problem Details response)
	ErrorHandler func(http.ResponseWriter, *http.Request, *Error)

	// ExcludedPaths contains request paths that bypass version negotiation and
	// are passed to the router unchanged. Use it for unversioned endpoints such
	// as health checks, metrics, and OpenAPI documents.
	//
	// Supports exact matches, prefixes (paths ending with /), and wildcard
	// suffix matches (paths ending with *).
	// Default: nil
	ExcludedPaths []string
}

// Error describes a version negotiation failure.
type Error struct {
	// Status is the HTTP status code the default handler would use.
	Status int

	// Detail is a human-readable description.
	Detail string

	// RequestedVersion is the unsupported API-Version value, when applicable.
	RequestedVersion string

	// RequestedMediaType is the Accept value that could not be satisfied,
	// when applicable.
	RequestedMediaType string

	// Version is the retired version, when applicable.
	Version string

	// SupportedVersions lists the registered versions.
	SupportedVersions []string

	// SupportedMediaTypes lists the registered vendor media types, when
	// media type negotiation is configured.
	SupportedMediaTypes []string
}

// Error implements the error interface.
func (e *Error) Error() string {
	return e.Detail
}

// Versioning negotiates an API version and rewrites the request path to the
// matching version prefix.
type Versioning struct {
	current             string
	header              string
	versions            map[string]Version
	names               []string
	mediaTypePrefix     string
	mediaTypeSuffix     string
	mediaTypeConfigured bool
	errorHandler        func(http.ResponseWriter, *http.Request, *Error)
	excludedPaths       []string
}

// New creates a versioning middleware. It panics on invalid configuration,
// matching the other zerohttp middleware constructors.
func New(cfg Config) *Versioning {
	if cfg.Current == "" {
		panic("versioning: Current is required")
	}
	if len(cfg.Versions) == 0 {
		panic("versioning: at least one version is required")
	}
	if cfg.Header == "" && !cfg.DisableHeader {
		cfg.Header = DefaultHeader
	}
	if cfg.DisableHeader {
		cfg.Header = ""
	}

	v := &Versioning{
		current:       normalizeName(cfg.Current),
		header:        cfg.Header,
		versions:      make(map[string]Version, len(cfg.Versions)),
		errorHandler:  cfg.ErrorHandler,
		excludedPaths: slices.Clone(cfg.ExcludedPaths),
	}

	if cfg.MediaType != "" {
		if strings.Contains(cfg.MediaType, ";") {
			panic("versioning: MediaType must not contain parameters")
		}
		prefix, suffix, ok := strings.Cut(cfg.MediaType, versionPlaceholder)
		if !ok || strings.Contains(suffix, versionPlaceholder) {
			panic("versioning: MediaType must contain exactly one " + versionPlaceholder + " placeholder")
		}
		sample := strings.Replace(cfg.MediaType, versionPlaceholder, "v1", 1)
		if _, _, err := mime.ParseMediaType(sample); err != nil {
			panic("versioning: invalid MediaType: " + err.Error())
		}
		v.mediaTypePrefix = strings.ToLower(prefix)
		v.mediaTypeSuffix = strings.ToLower(suffix)
		v.mediaTypeConfigured = true
	}

	for _, version := range cfg.Versions {
		name := normalizeName(version.Name)
		if name == "" {
			panic("versioning: version name is required")
		}
		if err := validateVersionName(name); err != nil {
			panic("versioning: " + err.Error())
		}
		if _, exists := v.versions[name]; exists {
			panic("versioning: duplicate version " + name)
		}
		version.Name = name
		v.versions[name] = version
		v.names = append(v.names, name)
	}
	sort.Strings(v.names)

	if _, ok := v.versions[v.current]; !ok {
		panic("versioning: Current version " + v.current + " is not registered")
	}
	if v.versions[v.current].Retired {
		panic("versioning: Current version " + v.current + " is retired")
	}

	return v
}

// Middleware returns the negotiation middleware. Install it with app.Pre so
// it runs before routing.
func (v *Versioning) Middleware() zerohttp.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			escapedPath := r.URL.EscapedPath()
			if !mwutil.ShouldProcessMiddleware(escapedPath, nil, v.excludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			if v.header != "" {
				addVary(w, v.header)
			}
			if v.mediaTypeConfigured {
				addVary(w, httpx.HeaderAccept)
			}

			if pathVersion := v.pathVersion(path); pathVersion != "" {
				// The path already names a registered version. Path wins.
				if v.versions[pathVersion].Retired {
					v.retired(w, r, pathVersion)
					return
				}

				// Accept non-canonical path versions (e.g. /V1 or /1) by
				// rewriting them to the registered prefix before routing.
				first, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
				if first != pathVersion {
					ctx := mwutil.WithOriginalPath(r.Context(), path)
					ctx = mwutil.WithEscapedPath(ctx, escapedPath)
					r = r.WithContext(ctx)
					// Copy the URL before rewriting it. The middleware must not
					// mutate the *url.URL shared with the caller or with an
					// earlier version of the request.
					urlCopy := *r.URL
					r.URL = &urlCopy
					r.URL.Path = versionPath(pathVersion, strings.TrimPrefix(path, "/"+first))
					if r.URL.RawPath != "" {
						// Keep the escaped form consistent with Path so encoded
						// slashes survive ServeMux matching.
						rawFirst, _, _ := strings.Cut(strings.TrimPrefix(r.URL.RawPath, "/"), "/")
						r.URL.RawPath = versionPath(pathVersion, strings.TrimPrefix(r.URL.RawPath, "/"+rawFirst))
					}
				}

				v.setVersionHeaders(w, pathVersion)
				next.ServeHTTP(w, r)
				return
			}

			version := v.current
			contentType := ""

			if v.header != "" {
				if requested := r.Header.Get(v.header); requested != "" {
					name := normalizeName(requested)
					if _, ok := v.versions[name]; !ok {
						v.unsupportedVersion(w, r, requested)
						return
					}
					version = name
				} else if v.mediaTypeConfigured {
					negotiated, negotiatedType, ok := v.negotiateAccept(r)
					if !ok {
						v.unsupportedMediaType(w, r)
						return
					}
					if negotiated != "" {
						version = negotiated
						contentType = negotiatedType
					}
				}
			} else if v.mediaTypeConfigured {
				negotiated, negotiatedType, ok := v.negotiateAccept(r)
				if !ok {
					v.unsupportedMediaType(w, r)
					return
				}
				if negotiated != "" {
					version = negotiated
					contentType = negotiatedType
				}
			}

			if v.versions[version].Retired {
				v.retired(w, r, version)
				return
			}

			v.setVersionHeaders(w, version)

			ctx := mwutil.WithOriginalPath(r.Context(), path)
			ctx = mwutil.WithEscapedPath(ctx, escapedPath)
			r = r.WithContext(ctx)
			// Copy the URL before rewriting it. The middleware must not mutate
			// the *url.URL shared with the caller or with an earlier version of
			// the request.
			urlCopy := *r.URL
			r.URL = &urlCopy
			r.URL.Path = versionPath(version, path)
			if r.URL.RawPath != "" {
				r.URL.RawPath = versionPath(version, r.URL.RawPath)
			}

			w = &rewriteWriter{
				ResponseWriter: rwutil.NewResponseWriter(w),
				contentType:    contentType,
				version:        version,
				host:           r.Host,
			}

			next.ServeHTTP(w, r)
		})
	}
}

// Group returns a router scoped to version name. Routes registered on it are
// prefixed with "/<name>".
//
// Deprecation and successor headers are added by [Versioning.Middleware] for
// every request that selects the version, so they also appear on 404, 405, and
// auto-generated OPTIONS responses.
func (v *Versioning) Group(r zerohttp.Router, name string) zerohttp.Router {
	name = normalizeName(name)
	if _, ok := v.versions[name]; !ok {
		panic("versioning: version " + name + " is not registered")
	}

	var out zerohttp.Router
	r.Group(func(gr zerohttp.Router) {
		out = &group{Router: gr, prefix: "/" + name}
	})
	return out
}

// SupportedVersions returns the registered version names in sorted order.
func (v *Versioning) SupportedVersions() []string {
	return slices.Clone(v.names)
}

// setVersionHeaders adds the deprecation and successor metadata for version to
// the response. It runs before routing so the headers also cover 404, 405, and
// auto-generated OPTIONS responses for the version.
func (v *Versioning) setVersionHeaders(w http.ResponseWriter, version string) {
	info := v.versions[version]

	if !info.Deprecation.Since.IsZero() {
		w.Header().Set(httpx.HeaderDeprecation, deprecation.FormatDeprecation(info.Deprecation.Since))
	}
	if !info.Deprecation.Sunset.IsZero() {
		w.Header().Set(httpx.HeaderSunset, deprecation.FormatSunset(info.Deprecation.Sunset))
	}
	if info.Deprecation.Link != "" {
		w.Header().Add(httpx.HeaderLink, "<"+info.Deprecation.Link+`>; rel="deprecation"`)
	}
	if info.Successor != "" {
		w.Header().Add(httpx.HeaderLink, "<"+info.Successor+`>; rel="successor-version"`)
	}
}

// OriginalPath returns the request path before version negotiation rewrote it.
func OriginalPath(r *http.Request) string {
	return mwutil.OriginalPath(r)
}

func (v *Versioning) pathVersion(path string) string {
	if !strings.HasPrefix(path, "/") {
		return ""
	}
	segment, _, _ := strings.Cut(path[1:], "/")
	name := normalizeName(segment)
	if _, ok := v.versions[name]; ok {
		return name
	}
	return ""
}

func (v *Versioning) unsupportedVersion(w http.ResponseWriter, r *http.Request, requested string) {
	v.renderError(w, r, &Error{
		Status:              http.StatusBadRequest,
		Detail:              "Unsupported API version",
		RequestedVersion:    requested,
		SupportedVersions:   v.names,
		SupportedMediaTypes: v.supportedMediaTypes(),
	})
}

// negotiateAccept returns the version and vendor media type selected from the
// Accept header. It returns ok=false when the client requested only vendor
// media types with unsupported versions.
func (v *Versioning) negotiateAccept(r *http.Request) (version, contentType string, ok bool) {
	entries := negotiate.Parse(r.Header.Values(httpx.HeaderAccept))

	bestVersion := ""
	bestQ := -1.0
	bestIndex := 0
	hasVendor := false
	fallback := false

	for _, entry := range entries {
		if entry.Q <= 0 {
			continue // honor q=0 refusals
		}

		switch entry.MediaType {
		case httpx.MIMEApplicationJSON, "application/*", "*/*":
			fallback = true
			continue
		}

		if !v.isVersionMediaType(entry.MediaType) {
			continue
		}
		hasVendor = true

		name, found := v.versionFromMediaType(entry.MediaType)
		if !found {
			continue
		}
		if entry.Q > bestQ || (entry.Q == bestQ && entry.Index < bestIndex) {
			bestVersion = name
			bestQ = entry.Q
			bestIndex = entry.Index
		}
	}

	if bestVersion != "" {
		return bestVersion, v.mediaTypeFor(bestVersion), true
	}
	if hasVendor && !fallback {
		return "", "", false
	}
	return "", "", true
}

func (v *Versioning) isVersionMediaType(mediaType string) bool {
	return strings.HasPrefix(mediaType, v.mediaTypePrefix) &&
		strings.HasSuffix(mediaType, v.mediaTypeSuffix)
}

func (v *Versioning) versionFromMediaType(mediaType string) (string, bool) {
	rest := strings.TrimPrefix(mediaType, v.mediaTypePrefix)
	rest = strings.TrimSuffix(rest, v.mediaTypeSuffix)
	name := normalizeName(rest)
	if _, ok := v.versions[name]; !ok {
		return "", false
	}
	return name, true
}

func (v *Versioning) mediaTypeFor(version string) string {
	return v.mediaTypePrefix + version + v.mediaTypeSuffix
}

func (v *Versioning) supportedMediaTypes() []string {
	if !v.mediaTypeConfigured {
		return nil
	}
	types := make([]string, 0, len(v.names))
	for _, name := range v.names {
		types = append(types, v.mediaTypeFor(name))
	}
	return types
}

func (v *Versioning) unsupportedMediaType(w http.ResponseWriter, r *http.Request) {
	v.renderError(w, r, &Error{
		Status:              http.StatusNotAcceptable,
		Detail:              "Unsupported API media type",
		RequestedMediaType:  r.Header.Get(httpx.HeaderAccept),
		SupportedVersions:   v.names,
		SupportedMediaTypes: v.supportedMediaTypes(),
	})
}

func (v *Versioning) retired(w http.ResponseWriter, r *http.Request, version string) {
	v.setVersionHeaders(w, version)

	v.renderError(w, r, &Error{
		Status:              http.StatusGone,
		Detail:              "API version is no longer available",
		Version:             version,
		SupportedVersions:   v.names,
		SupportedMediaTypes: v.supportedMediaTypes(),
	})
}

func (v *Versioning) renderError(w http.ResponseWriter, r *http.Request, err *Error) {
	if v.errorHandler != nil {
		v.errorHandler(w, r, err)
		return
	}

	detail := problem.NewDetail(err.Status, err.Detail)
	detail.Set("supported_versions", err.SupportedVersions)
	if len(err.SupportedMediaTypes) > 0 {
		detail.Set("supported_media_types", err.SupportedMediaTypes)
	}
	if err.RequestedVersion != "" {
		detail.Set("requested_version", err.RequestedVersion)
	}
	if err.RequestedMediaType != "" {
		detail.Set("requested_media_type", err.RequestedMediaType)
	}
	if err.Version != "" {
		detail.Set("version", err.Version)
	}
	_ = detail.RenderAuto(w, r)
}

// rewriteWriter rewrites a plain JSON Content-Type to the vendor media type
// negotiated from Accept, and rewrites internal versioned redirects back to
// public paths. Problem Details and non-JSON responses are left alone.
type rewriteWriter struct {
	*rwutil.ResponseWriter
	contentType string
	version     string
	host        string
}

func (w *rewriteWriter) WriteHeader(code int) {
	w.applyContentType(code)
	w.rewriteLocation()
	w.ResponseWriter.WriteHeader(code)
}

func (w *rewriteWriter) Write(p []byte) (int, error) {
	if !w.HeaderWritten() {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

func (w *rewriteWriter) ReadFrom(r io.Reader) (int64, error) {
	if !w.HeaderWritten() {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.ReadFrom(r)
}

func (w *rewriteWriter) applyContentType(code int) {
	if w.contentType == "" {
		return
	}
	if !status.BodyAllowed(code) {
		return
	}

	header := w.Header()
	current := header.Get(httpx.HeaderContentType)
	if current == "" {
		return
	}

	mediaType, params, err := mime.ParseMediaType(current)
	if err != nil {
		return
	}
	if mediaType != httpx.MIMEApplicationJSON {
		return
	}
	header.Set(httpx.HeaderContentType, mime.FormatMediaType(w.contentType, params))
}

func (w *rewriteWriter) rewriteLocation() {
	header := w.Header()
	location := header.Get(httpx.HeaderLocation)
	if location == "" {
		return
	}

	u, err := url.Parse(location)
	if err != nil {
		return
	}
	if u.Host != "" && !strings.EqualFold(u.Host, w.host) {
		return
	}

	prefix := "/" + w.version
	if u.Path != prefix && !strings.HasPrefix(u.Path, prefix+"/") {
		return
	}

	u.Path = strings.TrimPrefix(u.Path, prefix)
	if u.Path == "" {
		u.Path = "/"
	}
	if u.RawPath != "" {
		u.RawPath = strings.TrimPrefix(u.RawPath, prefix)
		if u.RawPath == "" {
			u.RawPath = "/"
		}
	}
	header.Set(httpx.HeaderLocation, u.String())
}

// group prefixes every registered path with a version segment.
type group struct {
	zerohttp.Router
	prefix string
}

var _ zerohttp.Router = (*group)(nil)

func (g *group) path(path string) string {
	if path == "" || path == "/" {
		return g.prefix
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return g.prefix + path
}

func (g *group) DELETE(path string, h http.Handler, mw ...zerohttp.MiddlewareFunc) {
	g.Router.DELETE(g.path(path), h, mw...)
}

func (g *group) GET(path string, h http.Handler, mw ...zerohttp.MiddlewareFunc) {
	g.Router.GET(g.path(path), h, mw...)
}

func (g *group) HEAD(path string, h http.Handler, mw ...zerohttp.MiddlewareFunc) {
	g.Router.HEAD(g.path(path), h, mw...)
}

func (g *group) OPTIONS(path string, h http.Handler, mw ...zerohttp.MiddlewareFunc) {
	g.Router.OPTIONS(g.path(path), h, mw...)
}

func (g *group) PATCH(path string, h http.Handler, mw ...zerohttp.MiddlewareFunc) {
	g.Router.PATCH(g.path(path), h, mw...)
}

func (g *group) POST(path string, h http.Handler, mw ...zerohttp.MiddlewareFunc) {
	g.Router.POST(g.path(path), h, mw...)
}

func (g *group) PUT(path string, h http.Handler, mw ...zerohttp.MiddlewareFunc) {
	g.Router.PUT(g.path(path), h, mw...)
}

func (g *group) CONNECT(path string, h http.Handler, mw ...zerohttp.MiddlewareFunc) {
	g.Router.CONNECT(g.path(path), h, mw...)
}

func (g *group) Group(fn func(zerohttp.Router)) {
	g.Router.Group(func(inner zerohttp.Router) {
		fn(&group{Router: inner, prefix: g.prefix})
	})
}

func (g *group) Files(prefix string, fsys fs.FS, dir string) {
	g.Router.Files(g.path(prefix), fsys, dir)
}

func (g *group) FilesDir(prefix, dir string) {
	g.Router.FilesDir(g.path(prefix), dir)
}

// Static registers a single-page application on the underlying router. Static
// serving is not version-scoped: the application is served at the root, not
// under the version prefix. Register it once, and add its paths to
// Config.ExcludedPaths when version negotiation should not rewrite them.
func (g *group) Static(fsys fs.FS, dir string, cfg zerohttp.StaticConfig) {
	g.Router.Static(fsys, dir, cfg)
}

// StaticDir registers a single-page application from dir on the underlying
// router. Like Static, it serves at the root and is not version-scoped.
func (g *group) StaticDir(dir string, cfg zerohttp.StaticConfig) {
	g.Router.StaticDir(dir, cfg)
}

func normalizeName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return ""
	}
	if !strings.HasPrefix(name, "v") {
		name = "v" + name
	}
	return name
}

// validateVersionName checks a normalized version name.
func validateVersionName(name string) error {
	if len(name) > maxVersionNameLength {
		return fmt.Errorf("version name %q is longer than %d characters", name, maxVersionNameLength)
	}
	if !versionNamePattern.MatchString(name) {
		return fmt.Errorf("invalid version name %q: use letters, digits, dots, hyphens, and underscores after a leading v", name)
	}
	return nil
}

func versionPath(version, path string) string {
	if path == "" || path == "/" {
		return "/" + version
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return "/" + version + path
}

func addVary(w http.ResponseWriter, name string) {
	for _, value := range w.Header().Values(httpx.HeaderVary) {
		for token := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), name) {
				return
			}
		}
	}
	w.Header().Add(httpx.HeaderVary, name)
}
