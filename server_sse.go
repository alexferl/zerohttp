// This file provides access to the SSE provider configured through
// [ExtensionsConfig.SSEProvider].

package zerohttp

import "go.zerohttp.dev/zerohttp/v2/sse"

// SSEProvider returns the configured SSE provider (if any).
// Returns nil if no SSE provider has been configured.
func (s *Server) SSEProvider() sse.Provider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sseProvider
}
