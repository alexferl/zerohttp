package trailingslash

import (
	"net/http"
	"strings"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
)

// New creates a trailing slash middleware with the provided configuration that handles
// trailing slashes in URLs.
//
// IMPORTANT: Register routes WITHOUT trailing slashes to use this middleware.
// If you register "/docs/", Go's ServeMux auto-redirects "/docs" before
// middleware runs, bypassing this middleware entirely.
//
// Good:  router.GET("/docs", handler)  // middleware handles the redirect
// Bad:   router.GET("/docs/", handler) // ServeMux handles the redirect
//
// New panics when Action is unknown or RedirectCode is not one of 301, 302,
// 303, 307, or 308.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("trailingslash.New", cfg); ok {
		c = user.withDefaults()
	}
	validateConfig(c)
	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "TrailingSlash")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			path := r.URL.Path

			// Don't modify root path
			if path == "/" {
				next.ServeHTTP(w, r)
				return
			}

			hasTrailingSlash := strings.HasSuffix(path, "/")
			needsChange := false
			if c.PreferTrailingSlash && !hasTrailingSlash {
				// Want trailing slash but don't have it
				needsChange = true
			} else if !c.PreferTrailingSlash && hasTrailingSlash {
				// Don't want trailing slash but have it
				needsChange = true
			}

			if !needsChange {
				next.ServeHTTP(w, r)
				return
			}

			switch c.Action {
			case RedirectAction:
				// Build new URL with corrected path, preserving RawPath so
				// encoded characters such as %2F keep their spelling.
				newURL := *r.URL
				newURL.Path, newURL.RawPath = canonicalPath(r.URL.Path, r.URL.RawPath, c.PreferTrailingSlash)
				http.Redirect(w, r, newURL.String(), c.RedirectCode)
				return

			case StripAction:
				if hasTrailingSlash {
					r.URL.Path, r.URL.RawPath = canonicalPath(r.URL.Path, r.URL.RawPath, false)
				}
				next.ServeHTTP(w, r)
				return

			case AppendAction:
				if !hasTrailingSlash {
					r.URL.Path, r.URL.RawPath = canonicalPath(r.URL.Path, r.URL.RawPath, true)
				}
				next.ServeHTTP(w, r)
				return
			}
		})
	}
}

// canonicalPath adds or removes one trailing slash from path and its escaped
// form, so the two stay consistent.
func canonicalPath(path, rawPath string, addSlash bool) (string, string) {
	if addSlash {
		path += "/"
		if rawPath != "" {
			rawPath += "/"
		}
		return path, rawPath
	}

	path = strings.TrimSuffix(path, "/")
	if path == "" {
		path = "/"
	}
	if rawPath != "" {
		rawPath = strings.TrimSuffix(rawPath, "/")
		if rawPath == "" {
			rawPath = "/"
		}
	}
	return path, rawPath
}
