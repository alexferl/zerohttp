// This file provides access to the WebSocket upgrader configured through
// [ExtensionsConfig.WebSocketUpgrader].

package zerohttp

import "go.zerohttp.dev/zerohttp/v2/extensions/websocket"

// WebSocketUpgrader returns the configured WebSocket upgrader (if any).
// Returns nil if no WebSocket upgrader has been configured.
func (s *Server) WebSocketUpgrader() websocket.Upgrader {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.webSocketUpgrader
}
