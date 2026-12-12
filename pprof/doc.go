// Package pprof provides Go runtime profiling endpoints.
//
// This package registers standard Go pprof handlers at configurable paths
// with auto-generated authentication for security.
//
// # Quick Start
//
// Use the default configuration:
//
//	app := zh.New()
//	pp := pprof.New(app)
//	if pp.Auth != nil {
//	    log.Printf("pprof credentials: %s / %s", pp.Auth.Username, pp.Auth.Password)
//	}
//
// Access profiles at http://localhost:8080/debug/pprof/
//
// # Separate Admin Server
//
// Use [NewHandler] to serve pprof on a dedicated admin listener instead of the
// application server:
//
//	handler, pp := pprof.NewHandler()
//	admin := &http.Server{Addr: "127.0.0.1:6060", Handler: handler}
//	go admin.ListenAndServe()
//
// # Configuration
//
// Customize endpoints or provide explicit credentials:
//
//	// Override specific fields (uses defaults for rest)
//	pprof.New(app, pprof.Config{
//	    Prefix: "/admin/pprof",
//	})
//
//	// Full custom config
//	pprof.New(app, pprof.Config{
//	    Prefix: "/debug/pprof",
//	    Auth: &pprof.AuthConfig{
//	        Username: "admin",
//	        Password: "secret",
//	    },
//	})
//
// Prefixes are normalized: leading and trailing slashes are added or removed
// as needed, so "/debug/pprof/" and "debug/pprof" both mount at
// "/debug/pprof".
//
// If Auth is nil, a secure password is auto-generated and available via pp.Auth.
// Log the generated password only for local development; in production, supply
// credentials through configuration or a secret manager.
// If password generation fails, New panics instead of using a known fallback.
// Set Auth to &AuthConfig{} with empty Username/Password to disable auth;
// pp.Auth is nil in that case.
// A partial AuthConfig with only one field set panics.
//
// Disabling a profile prevents it from being served directly or through the
// index page. The allocs profile has its own EnableAllocs toggle.
//
// # Security
//
// The default AllowedIPs allowlist only sees the TCP peer address. Behind a
// same-host reverse proxy every request appears to come from 127.0.0.1, so the
// allowlist does not restrict external clients. Set TrustProxy only when the
// proxy sets or overwrites X-Forwarded-For or X-Real-IP; otherwise clients can
// spoof those headers. If the proxy does not sanitize them, disable the IP
// allowlist and rely on authentication and network policy.
//
// # Available Endpoints
//
// The following profiles are available (when enabled):
//   - /debug/pprof/ - Index page listing all profiles
//   - /debug/pprof/cmdline - Command line arguments
//   - /debug/pprof/profile - CPU profile (30 seconds by default)
//   - /debug/pprof/symbol - Symbol lookup
//   - /debug/pprof/trace - Execution trace
//   - /debug/pprof/heap - Heap profile
//   - /debug/pprof/goroutine - Goroutine profile
//   - /debug/pprof/threadcreate - Thread creation profile
//   - /debug/pprof/block - Block profile
//   - /debug/pprof/mutex - Mutex profile
//   - /debug/pprof/allocs - Allocs profile
package pprof
