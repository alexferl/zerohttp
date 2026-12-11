package zerohttp

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// routeMatcher mirrors the router's ServeMux registrations so 404/405
// decisions and introspection use the same matching semantics as dispatch.
//
// Each method gets its own ServeMux because ServeMux allows overlapping
// patterns with different methods (for example, GET /users/{id} and POST
// /users/me can coexist), while patterns within one method must not conflict.
type routeMatcher struct {
	mu     sync.RWMutex
	muxes  map[string]*http.ServeMux
	public map[string]string // ServeMux pattern, e.g. "GET /users/{id}" -> registered API pattern
	noop   http.Handler
}

// newRouteMatcher returns an empty matcher.
func newRouteMatcher() *routeMatcher {
	return &routeMatcher{
		muxes:  make(map[string]*http.ServeMux),
		public: make(map[string]string),
		noop:   http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
	}
}

// add registers a ServeMux pattern and records the API pattern that
// introspection should report for it. servePattern must include a method,
// for example "GET /users/{id}".
func (m *routeMatcher) add(servePattern, publicPattern string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	method, _, ok := strings.Cut(servePattern, " ")
	if !ok {
		return
	}
	mux := m.muxes[method]
	if mux == nil {
		mux = &http.ServeMux{}
		m.muxes[method] = mux
	}
	mux.Handle(servePattern, m.noop)
	m.public[servePattern] = publicPattern
}

// resolveRequest returns the registered API pattern for a request. When
// ServeMux has already populated r.Pattern, that pattern is authoritative.
// Otherwise the method and concrete path are resolved against the registry.
func (m *routeMatcher) resolveRequest(req *http.Request) (string, bool) {
	if req == nil {
		return "", false
	}
	if req.Pattern != "" {
		if public, ok := m.publicPattern(req.Pattern); ok {
			return public, true
		}
		// The bare "/" pattern is the router's catch-all, which handles
		// unmatched requests and is not a registered route.
		if req.Pattern == "/" {
			return "", false
		}
	}
	if req.URL == nil {
		return "", false
	}
	return m.resolveMethod(req.Method, req.URL.Path)
}

// resolveMethod returns the registered API pattern for a method and concrete
// path. HEAD falls back to GET, matching ServeMux, and OPTIONS resolves to the
// path's route because the router generates OPTIONS responses automatically.
func (m *routeMatcher) resolveMethod(method, path string) (string, bool) {
	if path == "" {
		return "", false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	if public, ok := m.lookupLocked(method, path); ok {
		return public, true
	}
	if method == http.MethodHead {
		if public, ok := m.lookupLocked(http.MethodGet, path); ok {
			return public, true
		}
	}
	if method == http.MethodOptions {
		if match, ok := m.resolvePathLocked(path); ok {
			return match.public, true
		}
	}
	return "", false
}

// resolvePath reports whether any registered method matches path and returns
// a deterministic representative pattern together with every matching method.
func (m *routeMatcher) resolvePath(path string) (pathMatch, bool) {
	if path == "" {
		return pathMatch{}, false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.resolvePathLocked(path)
}

// lookupLocked resolves a concrete method and path to its API pattern.
// The caller must hold m.mu.
func (m *routeMatcher) lookupLocked(method, path string) (string, bool) {
	mux := m.muxes[method]
	if mux == nil {
		return "", false
	}
	_, servePattern := mux.Handler(&http.Request{
		Method: method,
		URL:    &url.URL{Path: path},
	})
	if servePattern == "" {
		return "", false
	}
	public, ok := m.public[servePattern]
	return public, ok
}

// resolvePathLocked collects every method whose patterns match path.
// The caller must hold m.mu.
func (m *routeMatcher) resolvePathLocked(path string) (pathMatch, bool) {
	methods := make([]string, 0, len(m.muxes))
	for method := range m.muxes {
		methods = append(methods, method)
	}
	slices.Sort(methods)

	match := pathMatch{methods: make(map[string]bool, len(methods))}
	bestScore := 0
	found := false

	for _, method := range methods {
		_, servePattern := m.muxes[method].Handler(&http.Request{
			Method: method,
			URL:    &url.URL{Path: path},
		})
		if servePattern == "" {
			continue
		}
		public, ok := m.public[servePattern]
		if !ok {
			continue
		}

		found = true
		match.methods[method] = true

		// The same path can match different patterns for different methods.
		// Pick the most specific one, with lexical and then method-order
		// tie-breaks, so auto-generated responses and labels are stable.
		score := patternSpecificity(public)
		if match.public == "" || score > bestScore || (score == bestScore && public < match.public) {
			match.public = public
			match.serve = servePattern
			bestScore = score
		}
	}

	return match, found
}

// publicPattern resolves a ServeMux pattern to the registered API pattern.
func (m *routeMatcher) publicPattern(servePattern string) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	public, ok := m.public[servePattern]
	return public, ok
}

// pathMatch describes the routes that match a concrete path.
type pathMatch struct {
	// public is the registered API pattern reported by introspection.
	public string

	// serve is the ServeMux pattern that matched, including the method.
	serve string

	// methods contains every registered method that matches the path.
	methods map[string]bool
}
