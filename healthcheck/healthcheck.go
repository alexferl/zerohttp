package healthcheck

import (
	"fmt"
	"net/http"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"

	zh "go.zerohttp.dev/zerohttp/v2"
)

// Router is the minimal route registration interface used by [New].
// [*zh.Server] implements it; tests and custom servers can implement it too.
type Router interface {
	GET(path string, h http.Handler, mw ...zh.MiddlewareFunc)
}

// Config holds the healthcheck configuration
type Config struct {
	// LivenessEndpoint is the path for the liveness probe endpoint.
	// Default: "/livez"
	LivenessEndpoint string

	// LivenessHandler is the handler for the liveness probe.
	// Default: returns "ok" with 200 status
	LivenessHandler zh.HandlerFunc

	// DisableLiveness disables registration of the liveness endpoint.
	DisableLiveness bool

	// ReadinessEndpoint is the path for the readiness probe endpoint.
	// Default: "/readyz"
	ReadinessEndpoint string

	// ReadinessHandler is the handler for the readiness probe.
	// Default: returns "ok" with 200 status
	ReadinessHandler zh.HandlerFunc

	// DisableReadiness disables registration of the readiness endpoint.
	DisableReadiness bool

	// StartupEndpoint is the path for the startup probe endpoint.
	// Default: "/startupz"
	StartupEndpoint string

	// StartupHandler is the handler for the startup probe.
	// Default: returns "ok" with 200 status
	StartupHandler zh.HandlerFunc

	// DisableStartup disables registration of the startup endpoint.
	DisableStartup bool
}

// defaultHandler returns a simple "ok" response
func defaultHandler(w http.ResponseWriter, r *http.Request) error {
	w.WriteHeader(http.StatusOK)
	_, err := w.Write([]byte("ok"))
	return err
}

// DefaultConfig returns the default healthcheck configuration.
// Change this function to change system-wide defaults.
func DefaultConfig() Config {
	return Config{
		LivenessEndpoint:  "/livez",
		LivenessHandler:   defaultHandler,
		ReadinessEndpoint: "/readyz",
		ReadinessHandler:  defaultHandler,
		StartupEndpoint:   "/startupz",
		StartupHandler:    defaultHandler,
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.LivenessEndpoint != "" {
		d.LivenessEndpoint = c.LivenessEndpoint
	}
	if c.LivenessHandler != nil {
		d.LivenessHandler = c.LivenessHandler
	}
	d.DisableLiveness = c.DisableLiveness
	if c.ReadinessEndpoint != "" {
		d.ReadinessEndpoint = c.ReadinessEndpoint
	}
	if c.ReadinessHandler != nil {
		d.ReadinessHandler = c.ReadinessHandler
	}
	d.DisableReadiness = c.DisableReadiness
	if c.StartupEndpoint != "" {
		d.StartupEndpoint = c.StartupEndpoint
	}
	if c.StartupHandler != nil {
		d.StartupHandler = c.StartupHandler
	}
	d.DisableStartup = c.DisableStartup
	return d
}

// New creates and registers the healthcheck endpoints with the provided configuration.
// Uses DefaultConfig if no config is provided, or merges user config with defaults.
//
// Probes with a Disable flag set are not registered. New panics if two enabled
// probes use the same endpoint, because the second registration would silently
// replace the first.
//
// Examples:
//
//	// Use defaults
//	healthcheck.New(app)
//
//	// Override specific fields
//	healthcheck.New(app, healthcheck.Config{
//	    LivenessEndpoint: "/health/live",
//	})
//
//	// Disable probes that are not used
//	healthcheck.New(app, healthcheck.Config{
//	    DisableStartup: true,
//	})
//
//	// Full custom config
//	healthcheck.New(app, healthcheck.Config{
//	    LivenessEndpoint:  "/livez",
//	    LivenessHandler:   myCustomHandler,
//	    ReadinessEndpoint: "/readyz",
//	    ReadinessHandler:  myCustomHandler,
//	    StartupEndpoint:   "/startupz",
//	    StartupHandler:    myCustomHandler,
//	})
func New(app Router, cfg ...Config) {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("healthcheck.New", cfg); ok {
		c = user.withDefaults()
	}

	registered := make(map[string]string, 3)
	register := func(disabled bool, probe, endpoint string, handler zh.HandlerFunc) {
		if disabled {
			return
		}
		if existing, ok := registered[endpoint]; ok {
			panic(fmt.Sprintf("healthcheck: %s and %s probes cannot share endpoint %q", existing, probe, endpoint))
		}
		registered[endpoint] = probe
		app.GET(endpoint, handler)
	}

	register(c.DisableLiveness, "liveness", c.LivenessEndpoint, c.LivenessHandler)
	register(c.DisableReadiness, "readiness", c.ReadinessEndpoint, c.ReadinessHandler)
	register(c.DisableStartup, "startup", c.StartupEndpoint, c.StartupHandler)
}
