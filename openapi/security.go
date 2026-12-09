package openapi

import (
	"reflect"

	zh "github.com/alexferl/zerohttp"
)

// Security declares a security scheme and the middleware that implements it.
// Collect uses Middleware to infer which operations require the scheme.
type Security struct {
	// Name is the component name referenced by operations.
	Name string

	// Scheme describes the security scheme.
	Scheme SecurityScheme

	// Middleware is the middleware that enforces the scheme. It may be nil,
	// in which case the scheme is declared but never inferred.
	//
	// Inference matches middleware by constructor (its code pointer), not by
	// instance. Distinct values returned by the same constructor are therefore
	// indistinguishable. If an application uses such values for different
	// routes (for example separate admin and user jwtauth instances), attach a
	// path filter to each scheme with [Security.WithPathFilter] or set
	// Endpoint.Security explicitly on those routes.
	Middleware zh.MiddlewareFunc

	// AppliesTo optionally reports whether the scheme applies to a route path.
	// When nil, the scheme applies to every route whose middleware chain
	// contains Middleware. Use [Security.WithPathFilter] to set it.
	AppliesTo func(path string) bool
}

// WithPathFilter returns a copy of s whose inferred requirement only applies to
// paths for which fn returns true. This is useful when a middleware is
// installed on a group but skips some of its routes, for example
// jwtauth.Config.ExcludedPaths:
//
//	openapi.APIKey("cookieAuth", auth, "cookie", "access_token").
//	    WithPathFilter(jwtCfg.AppliesTo)
//
// fn receives the registered route pattern (for example
// "/api/{version}/notes"), not a concrete request path. Filters that use
// prefixes must account for parameters and wildcards, or the operation should
// set Endpoint.Security explicitly.
func (s Security) WithPathFilter(fn func(path string) bool) Security {
	s.AppliesTo = fn
	return s
}

// HTTPBasic declares an HTTP Basic security scheme.
func HTTPBasic(name string, mw zh.MiddlewareFunc) Security {
	return Security{
		Name:       name,
		Scheme:     SecurityScheme{Type: "http", Scheme: "basic"},
		Middleware: mw,
	}
}

// HTTPBearer declares an HTTP Bearer security scheme.
func HTTPBearer(name string, mw zh.MiddlewareFunc) Security {
	return Security{
		Name:       name,
		Scheme:     SecurityScheme{Type: "http", Scheme: "bearer"},
		Middleware: mw,
	}
}

// APIKey declares an API key security scheme. in is "header", "query", or
// "cookie"; param is the parameter name.
func APIKey(name string, mw zh.MiddlewareFunc, in, param string) Security {
	return Security{
		Name:       name,
		Scheme:     SecurityScheme{Type: "apiKey", In: in, Name: param},
		Middleware: mw,
	}
}

// MutualTLS declares a mutual TLS security scheme.
func MutualTLS(name string, mw zh.MiddlewareFunc) Security {
	return Security{
		Name:       name,
		Scheme:     SecurityScheme{Type: "mutualTLS"},
		Middleware: mw,
	}
}

// securityIndex maps middleware code pointers to schemes.
type securityIndex struct {
	byMiddleware map[uintptr][]Security
}

func newSecurityIndex(security []Security) *securityIndex {
	index := &securityIndex{byMiddleware: make(map[uintptr][]Security)}
	for _, scheme := range security {
		if scheme.Middleware == nil {
			continue
		}
		ptr := middlewarePointer(scheme.Middleware)
		index.byMiddleware[ptr] = append(index.byMiddleware[ptr], scheme)
	}
	return index
}

// requirements returns the security requirements for an operation. An explicit
// non-nil list wins; otherwise the route's middleware chain is matched against
// the declared schemes. path is the registered route pattern (which may contain
// parameters) used by path filters.
func (index *securityIndex) requirements(explicit []string, chain []zh.MiddlewareFunc, path string) []SecurityRequirement {
	if explicit != nil {
		return makeRequirements(explicit)
	}
	if index == nil {
		return nil
	}

	var requirements []SecurityRequirement
	seen := make(map[string]bool)
	for _, mw := range chain {
		for _, scheme := range index.byMiddleware[middlewarePointer(mw)] {
			if scheme.AppliesTo != nil && !scheme.AppliesTo(path) {
				continue
			}
			if seen[scheme.Name] {
				continue
			}
			seen[scheme.Name] = true
			requirements = append(requirements, SecurityRequirement{scheme.Name: {}})
		}
	}
	return requirements
}

func makeRequirements(names []string) []SecurityRequirement {
	requirements := make([]SecurityRequirement, 0, len(names))
	for _, name := range names {
		requirements = append(requirements, SecurityRequirement{name: {}})
	}
	return requirements
}

// middlewarePointer returns the code pointer of mw. Middleware created by the
// same constructor shares it, which is what allows inference to match the
// declared middleware against a route's chain. This also means separate
// instances from one constructor cannot be told apart; use path filters or
// Endpoint.Security to disambiguate them.
func middlewarePointer(mw zh.MiddlewareFunc) uintptr {
	if mw == nil {
		return 0
	}
	return reflect.ValueOf(mw).Pointer()
}
