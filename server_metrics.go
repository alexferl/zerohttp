// This file provides metrics server support. See [Server.Metrics] and [Server.MetricsAddr].

package zerohttp

import (
	"errors"
	"net"

	"github.com/alexferl/zerohttp/log"
	"github.com/alexferl/zerohttp/metrics"
)

// Metrics returns the metrics registry for collecting custom metrics.
// Returns nil if metrics are not enabled.
//
// Use this to create custom metrics in your handlers or middleware:
//
//	requests := app.Metrics().Counter("my_requests_total", "status")
//	requests.WithLabelValues("200").Inc()
func (s *Server) Metrics() metrics.Registry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.metricsRegistry
}

// MetricsAddr returns the actual network address the metrics listener is bound
// to, or nil if no metrics listener has been created yet.
//
// This method is thread-safe and can be called concurrently.
func (s *Server) MetricsAddr() net.Addr {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.metricsListener == nil {
		return nil
	}
	return s.metricsListener.Addr()
}

// ensureMetricsListener returns the metrics listener, creating one from the
// configured address when none was provided. created reports whether this call
// bound a new listener.
func (s *Server) ensureMetricsListener() (net.Listener, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.metricsListener != nil {
		return s.metricsListener, false, nil
	}
	if s.metricsServer == nil {
		return nil, false, errors.New("metrics server not configured")
	}

	ln, err := net.Listen("tcp", s.metricsServer.Addr)
	if err != nil {
		return nil, false, err
	}
	s.metricsListener = ln
	return ln, true, nil
}

// startMetricsServer starts the dedicated metrics server.
// It creates a listener if one doesn't exist and serves metrics.
func (s *Server) startMetricsServer() error {
	ln, _, err := s.ensureMetricsListener()
	if err != nil {
		return err
	}
	s.logger.Info("Starting metrics server...", log.F("addr", fmtHTTPAddr(ln.Addr().String())))
	return s.metricsServer.Serve(ln)
}
