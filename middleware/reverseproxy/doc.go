// Package reverseproxy provides reverse proxy middleware.
//
// Proxies requests to upstream servers with weighted load balancing and
// optional health checking.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/reverseproxy"
//
//	// Single upstream
//	app.Use(reverseproxy.New(reverseproxy.Config{
//	    Target: "http://localhost:8081",
//	}))
//
//	// Load balancing with weights
//	proxy := reverseproxy.NewProxy(reverseproxy.Config{
//	    Targets: []reverseproxy.Backend{
//	        {Target: "http://app1:8080", Weight: 3},
//	        {Target: "http://app2:8080", Weight: 1},
//	    },
//	    LoadBalancer:        reverseproxy.RoundRobin,
//	    HealthCheckInterval: 10 * time.Second,
//	    HealthCheckPath:     "/health",
//	})
//	app.RegisterShutdownHook("reverseproxy", func(context.Context) error {
//	    return proxy.Close()
//	})
//	app.Use(proxy.Handler)
//
// # Load balancing
//
// RoundRobin uses smooth weighted round-robin, Random selects with probability
// proportional to weight, and LeastConnections picks the backend with the
// fewest active connections relative to its weight. Unhealthy backends are
// skipped.
//
// # Health checks
//
// Health checks start when Config.HealthCheckInterval is positive. They use the
// configured Transport and a single shared HTTP client. New cannot stop the
// checks, so use NewProxy and call Close on shutdown when health checks are
// enabled.
//
// # Errors
//
// When no backend is healthy, the error handler receives ErrNoHealthyBackend.
// The default error handler returns a Problem Details 503 response for that
// case and 502 for upstream transport failures.
package reverseproxy
