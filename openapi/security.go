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
	Middleware zh.MiddlewareFunc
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

// securityIndex maps middleware code pointers to scheme names.
type securityIndex struct {
	byMiddleware map[uintptr]string
}

func newSecurityIndex(security []Security) *securityIndex {
	index := &securityIndex{byMiddleware: make(map[uintptr]string)}
	for _, scheme := range security {
		if scheme.Middleware == nil {
			continue
		}
		index.byMiddleware[middlewarePointer(scheme.Middleware)] = scheme.Name
	}
	return index
}

// requirements returns the security requirements for an operation. An explicit
// non-nil list wins; otherwise the route's middleware chain is matched against
// the declared schemes.
func (index *securityIndex) requirements(explicit []string, chain []zh.MiddlewareFunc) []SecurityRequirement {
	if explicit != nil {
		return makeRequirements(explicit)
	}
	if index == nil {
		return nil
	}

	var requirements []SecurityRequirement
	seen := make(map[string]bool)
	for _, mw := range chain {
		name, ok := index.byMiddleware[middlewarePointer(mw)]
		if !ok || seen[name] {
			continue
		}
		seen[name] = true
		requirements = append(requirements, SecurityRequirement{name: {}})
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
// declared middleware against a route's chain.
func middlewarePointer(mw zh.MiddlewareFunc) uintptr {
	if mw == nil {
		return 0
	}
	return reflect.ValueOf(mw).Pointer()
}
