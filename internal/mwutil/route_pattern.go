package mwutil

import (
	"context"
	"sync"
)

type routePatternKey struct{}

// RoutePatternState carries the pattern matched by the router from the inner
// handler chain to outer middleware. Context values propagate through the
// request copies that middleware create with WithContext, so a pointer stored
// in the context can be updated after ServeMux has matched the route.
type RoutePatternState struct {
	mu      sync.Mutex
	pattern string
}

// WithRoutePatternState stores state in ctx.
func WithRoutePatternState(ctx context.Context, state *RoutePatternState) context.Context {
	return context.WithValue(ctx, routePatternKey{}, state)
}

// RoutePatternStateFromContext returns the state stored by
// WithRoutePatternState, or nil when none is present.
func RoutePatternStateFromContext(ctx context.Context) *RoutePatternState {
	state, _ := ctx.Value(routePatternKey{}).(*RoutePatternState)
	return state
}

// Set records the pattern that matched the request.
func (s *RoutePatternState) Set(pattern string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.pattern = pattern
	s.mu.Unlock()
}

// Pattern returns the recorded pattern, or "" when the router has not matched
// the request.
func (s *RoutePatternState) Pattern() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pattern
}
