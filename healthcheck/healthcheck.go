package healthcheck

import (
	"net/http"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"

	zh "go.zerohttp.dev/zerohttp/v2"
)

// Config holds the healthcheck configuration
type Config struct {
	// LivenessEndpoint is the path for the liveness probe endpoint.
	// Default: "/livez"
	LivenessEndpoint string

	// LivenessHandler is the handler for the liveness probe.
	// Default: returns "ok" with 200 status
	LivenessHandler zh.HandlerFunc

	// ReadinessEndpoint is the path for the readiness probe endpoint.
	// Default: "/readyz"
	ReadinessEndpoint string

	// ReadinessHandler is the handler for the readiness probe.
	// Default: returns "ok" with 200 status
	ReadinessHandler zh.HandlerFunc

	// StartupEndpoint is the path for the startup probe endpoint.
	// Default: "/startupz"
	StartupEndpoint string

	// StartupHandler is the handler for the startup probe.
	// Default: returns "ok" with 200 status
	StartupHandler zh.HandlerFunc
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
	if c.ReadinessEndpoint != "" {
		d.ReadinessEndpoint = c.ReadinessEndpoint
	}
	if c.ReadinessHandler != nil {
		d.ReadinessHandler = c.ReadinessHandler
	}
	if c.StartupEndpoint != "" {
		d.StartupEndpoint = c.StartupEndpoint
	}
	if c.StartupHandler != nil {
		d.StartupHandler = c.StartupHandler
	}
	return d
}

// New creates and registers all healthcheck endpoints with the provided configuration.
// Uses DefaultConfig if no config is provided, or merges user config with defaults.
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
//	// Full custom config
//	healthcheck.New(app, healthcheck.Config{
//	    LivenessEndpoint:  "/livez",
//	    LivenessHandler:   myCustomHandler,
//	    ReadinessEndpoint: "/readyz",
//	    ReadinessHandler:  myCustomHandler,
//	    StartupEndpoint:   "/startupz",
//	    StartupHandler:    myCustomHandler,
//	})
func New(app *zh.Server, cfg ...Config) {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("healthcheck.New", cfg); ok {
		c = user.withDefaults()
	}
	app.GET(c.LivenessEndpoint, c.LivenessHandler)
	app.GET(c.ReadinessEndpoint, c.ReadinessHandler)
	app.GET(c.StartupEndpoint, c.StartupHandler)
}
