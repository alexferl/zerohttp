package zerohttp

import (
	"net/http"
	"slices"
	"strings"
)

// Route describes a registered route.
type Route struct {
	// Method is the HTTP method the route is registered for.
	Method string

	// Pattern is the registered path pattern, e.g. "/users/{id}".
	Pattern string

	// Middleware is the number of middleware applied to the route, including
	// server-level default middleware and the router's global middleware chain
	// at registration time.
	Middleware int
}

// Routes returns a snapshot of all routes registered on the router, including
// those registered by nested groups. The result is sorted by pattern and then
// method, so it is stable across calls.
//
// Example:
//
//	for _, route := range app.Routes() {
//	    fmt.Println(route.Method, route.Pattern)
//	}
func (r *defaultRouter) Routes() []Route {
	r.routesMu.RLock()
	defer r.routesMu.RUnlock()

	defaults := len(r.defaultChain)
	routes := make([]Route, 0, len(r.registeredRoutes))
	for pattern, methods := range r.registeredRoutes {
		for method := range methods {
			routes = append(routes, Route{
				Method:     method,
				Pattern:    pattern,
				Middleware: defaults + len(r.routeChain[pattern][method]),
			})
		}
	}

	slices.SortFunc(routes, func(a, b Route) int {
		if c := strings.Compare(a.Pattern, b.Pattern); c != 0 {
			return c
		}
		return strings.Compare(a.Method, b.Method)
	})

	return routes
}

// RoutePattern returns the registered path pattern that matches the given
// method and concrete path, e.g. "/users/{id}" for GET /users/42.
//
// It is intended for low-cardinality labels in metrics and logs. When several
// patterns match, the most specific one (the one with the most literal
// segments) is returned. It returns false when no route is registered for the
// method and path.
//
// Example:
//
//	pattern, ok := app.RoutePattern(r.Method, r.URL.Path)
func (r *defaultRouter) RoutePattern(method, path string) (string, bool) {
	r.routesMu.RLock()
	defer r.routesMu.RUnlock()

	// Fast path: exact match for static routes.
	if methods, ok := r.registeredRoutes[path]; ok {
		if methods[method] {
			return path, true
		}
		return "", false
	}

	// Parameterized match. Prefer the most specific pattern when several match.
	var best string
	bestScore := 0
	for pattern, methods := range r.registeredRoutes {
		if !methods[method] || !matchPattern(pattern, path) {
			continue
		}
		score := patternSpecificity(pattern)
		if best == "" || score > bestScore || (score == bestScore && pattern < best) {
			best, bestScore = pattern, score
		}
	}

	return best, best != ""
}

// RouteHandler returns the handler registered for the given method and
// registered path pattern. The handler is the one passed at registration,
// before any middleware is applied. Static file routes registered by Files,
// FilesDir, Static, and StaticDir are included.
//
// It returns false when no route is registered for the method and pattern.
func (r *defaultRouter) RouteHandler(method, pattern string) (http.Handler, bool) {
	r.routesMu.RLock()
	defer r.routesMu.RUnlock()

	methods, ok := r.routeHandlers[pattern]
	if !ok {
		return nil, false
	}
	h, ok := methods[method]
	return h, ok
}

// RouteMiddleware returns the middleware chain applied to the given method
// and registered path pattern. The chain includes server-level default
// middleware, the router's global middleware at registration time, followed
// by any route-specific middleware.
//
// It returns nil when no route is registered for the method and pattern.
func (r *defaultRouter) RouteMiddleware(method, pattern string) []MiddlewareFunc {
	r.routesMu.RLock()
	chain := slices.Clone(r.routeChain[pattern][method])
	defaults := slices.Clone(r.defaultChain)
	r.routesMu.RUnlock()

	if len(defaults) == 0 {
		return chain
	}
	return append(defaults, chain...)
}

// patternSpecificity scores a pattern by how specific it is. Literal segments
// score higher than parameters, which score higher than wildcards.
func patternSpecificity(pattern string) int {
	score := 0
	for _, segment := range strings.Split(strings.Trim(pattern, "/"), "/") {
		switch {
		case segment == "":
			continue
		case segment == "..." || (strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "...}")):
			score -= 2
		case strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}"):
			score--
		default:
			score += 2
		}
	}
	return score
}
