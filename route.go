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

	// Implicit reports whether the route is served without an explicit
	// registration. The only implicit routes are HEAD entries for GET routes,
	// which ServeMux dispatches to the GET handler. Their Method is HEAD,
	// their Middleware is the GET route's count, and RouteHandler and
	// RouteMiddleware resolve them to the GET handler and chain.
	Implicit bool
}

// Routes returns a snapshot of all routes registered on the router, including
// those registered by nested groups. The result is sorted by pattern and then
// method, so it is stable across calls.
//
// A GET route also serves HEAD, matching ServeMux dispatch, so an implicit
// HEAD entry is included unless HEAD was registered explicitly. The implicit
// entry reports the GET route's middleware and has [Route.Implicit] set.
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
		if methods[http.MethodGet] && !methods[http.MethodHead] {
			routes = append(routes, Route{
				Method:     http.MethodHead,
				Pattern:    pattern,
				Middleware: defaults + len(r.routeChain[pattern][http.MethodGet]),
				Implicit:   true,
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

// RoutePattern returns the registered path pattern for the request, e.g.
// "/users/{id}" for GET /users/42.
//
// When the request has already been routed by the server, the pattern
// ServeMux matched is returned. Before routing, the request is resolved
// against the same ServeMux semantics used for dispatch. Implicit HEAD
// requests resolve to their GET route, and OPTIONS requests resolve to the
// path's route because the router generates OPTIONS responses automatically.
// Unmatched requests return false.
//
// It is intended for low-cardinality labels in metrics and logs.
//
// Example:
//
//	pattern, ok := app.RoutePattern(r)
func (r *defaultRouter) RoutePattern(req *http.Request) (string, bool) {
	return r.match.resolveRequest(req)
}

// RoutePatternPath returns the registered path pattern for a method and
// concrete path, e.g. "/users/{id}" for GET /users/42.
//
// It is an approximation of [RoutePattern] for callers that do not have a
// request: it cannot see the pattern ServeMux matched. Prefer RoutePattern
// whenever a request is available.
func (r *defaultRouter) RoutePatternPath(method, path string) (string, bool) {
	return r.match.resolveMethod(method, path)
}

// RouteHandler returns the handler registered for the given method and
// registered path pattern. The handler is the one passed at registration,
// before any middleware is applied. Static file routes registered by Files,
// FilesDir, Static, and StaticDir are included.
//
// HEAD resolves to the GET handler when no HEAD route was registered, matching
// ServeMux dispatch.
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
	if !ok && method == http.MethodHead {
		h, ok = methods[http.MethodGet]
	}
	return h, ok
}

// RouteMiddleware returns the middleware chain applied to the given method
// and registered path pattern. The chain includes server-level default
// middleware, the router's global middleware at registration time, followed
// by any route-specific middleware.
//
// HEAD resolves to the GET chain when no HEAD route was registered, matching
// ServeMux dispatch. It returns nil when no route is registered for the
// method and pattern, even when default middleware exists.
func (r *defaultRouter) RouteMiddleware(method, pattern string) []MiddlewareFunc {
	r.routesMu.RLock()
	chain, ok := r.routeChain[pattern][method]
	if !ok && method == http.MethodHead {
		chain, ok = r.routeChain[pattern][http.MethodGet]
	}
	if !ok {
		r.routesMu.RUnlock()
		return nil
	}
	chain = slices.Clone(chain)
	defaults := slices.Clone(r.defaultChain)
	r.routesMu.RUnlock()

	if len(defaults) == 0 {
		return chain
	}
	return append(defaults, chain...)
}

// patternSpecificity scores a path pattern by how specific it is. Literal
// segments score higher than parameters, which score higher than wildcards.
// It is only used to pick a deterministic representative when a concrete path
// matches patterns registered for different methods; ServeMux itself decides
// which route handles a request.
func patternSpecificity(pattern string) int {
	score := 0
	for segment := range strings.SplitSeq(strings.Trim(pattern, "/"), "/") {
		switch {
		case segment == "":
			continue
		case segment == "{$}":
			// Matches only the end of the path, so it behaves like a literal.
			score++
		case strings.HasSuffix(segment, "...}") && strings.HasPrefix(segment, "{"):
			score -= 2
		case strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}"):
			score--
		default:
			score += 2
		}
	}
	return score
}
