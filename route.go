package zerohttp

import (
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
	// the router's global middleware chain at registration time.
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

	routes := make([]Route, 0, len(r.registeredRoutes))
	for pattern, methods := range r.registeredRoutes {
		for method := range methods {
			routes = append(routes, Route{
				Method:     method,
				Pattern:    pattern,
				Middleware: r.routeMiddleware[pattern][method],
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
