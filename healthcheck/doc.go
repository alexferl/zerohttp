// Package healthcheck provides [Kubernetes]-style health probe endpoints.
//
// This package implements liveness, readiness, and startup probes
// following the Kubernetes health check conventions.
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
//	            return zh.NewProblemDetail(http.StatusServiceUnavailable, "Database not ready").Render(w)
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
// [Kubernetes]: https://kubernetes.io/docs/concepts/configuration/liveness-readiness-startup-probes/
package healthcheck
