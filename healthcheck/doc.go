// Package healthcheck provides [Kubernetes]-style health probe endpoints.
//
// This package implements liveness, readiness, and startup probes
// following the Kubernetes health check conventions.
//
// The default handlers are static checks: they return 200 with the body "ok"
// and do not inspect dependencies. Provide custom handlers to check the state
// that matters for each probe.
//
// # Quick Start
//
// Use the default configuration:
//
//	app := zh.New()
//	healthcheck.New(app)
//
// Endpoints:
//   - GET /livez - Liveness probe (is the process running?)
//   - GET /readyz - Readiness probe (is the app ready to receive traffic?)
//   - GET /startupz - Startup probe (has the app started successfully?)
//
// # Custom Handlers
//
// Provide custom health check logic:
//
//	cfg := healthcheck.Config{
//	    ReadinessHandler: func(w http.ResponseWriter, r *http.Request) error {
//	        if !db.IsConnected() {
//	            return zh.NewProblemDetail(http.StatusServiceUnavailable, "Database not ready")
//	        }
//	        return zh.Render.Text(w, http.StatusOK, "ready")
//	    },
//	}
//	healthcheck.New(app, cfg)
//
// # Configuration
//
// Customize endpoints and handlers:
//
//	cfg := healthcheck.Config{
//	    LivenessEndpoint:  "/health",
//	    ReadinessEndpoint: "/ready",
//	    StartupEndpoint:   "/started",
//	}
//	healthcheck.New(app, cfg)
//
// Set DisableLiveness, DisableReadiness, or DisableStartup to skip
// registration of a probe. New panics when two enabled probes use the same
// endpoint.
//
// # Metrics
//
// Probe requests are recorded by the metrics middleware like any other route.
// To keep probes out of request metrics, add their endpoints to the metrics
// ExcludedPaths configuration.
//
// [Kubernetes]: https://kubernetes.io/docs/concepts/configuration/liveness-readiness-startup-probes/
package healthcheck
