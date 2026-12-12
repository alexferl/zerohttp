package pprof

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	stdpprof "net/http/pprof"
	"path"
	"slices"
	"strings"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// Router is the minimal server interface used by [New].
// [*zh.Server] implements it. Use [NewHandler] to mount pprof on a plain
// http.ServeMux or a separate admin server instead.
type Router interface {
	GET(path string, h http.Handler, mw ...zh.MiddlewareFunc)
	POST(path string, h http.Handler, mw ...zh.MiddlewareFunc)
	Logger() *slog.Logger
}

// PProf holds the pprof configuration and runtime information
type PProf struct {
	// Config is the configuration used
	Config Config

	// Auth contains the actual authentication config used (auto-generated or provided)
	Auth *AuthConfig
}

// Config holds the pprof configuration
type Config struct {
	// Prefix is the base path for all pprof endpoints
	// Default: "/debug/pprof"
	Prefix string

	// EnableIndex enables the index page listing all profiles
	// nil = use default (true)
	// Default: nil
	EnableIndex *bool

	// EnableCmdline enables the cmdline endpoint
	// nil = use default (true)
	// Default: nil
	EnableCmdline *bool

	// EnableProfile enables the CPU profile endpoint
	// nil = use default (true)
	// Default: nil
	EnableProfile *bool

	// EnableSymbol enables the symbol endpoint
	// nil = use default (true)
	// Default: nil
	EnableSymbol *bool

	// EnableTrace enables the trace endpoint
	// nil = use default (true)
	// Default: nil
	EnableTrace *bool

	// EnableHeap enables the heap profile endpoint
	// nil = use default (true)
	// Default: nil
	EnableHeap *bool

	// EnableAllocs enables the allocs profile endpoint
	// nil = use default (true)
	// Default: nil
	EnableAllocs *bool

	// EnableGoroutine enables the goroutine profile endpoint
	// nil = use default (true)
	// Default: nil
	EnableGoroutine *bool

	// EnableThreadCreate enables the threadcreate profile endpoint
	// nil = use default (true)
	// Default: nil
	EnableThreadCreate *bool

	// EnableBlock enables the block profile endpoint
	// nil = use default (true)
	// Default: nil
	EnableBlock *bool

	// EnableMutex enables the mutex profile endpoint
	// nil = use default (true)
	// Default: nil
	EnableMutex *bool

	// Auth is the basic auth configuration.
	// If nil, a random password will be generated and New panics if generation
	// fails. Set to &AuthConfig{} with empty Username/Password to disable auth.
	// A partial AuthConfig with only Username or only Password panics.
	// Default: nil (auto-generates secure password)
	Auth *AuthConfig

	// AllowedIPs restricts access to specific IPs or CIDR ranges.
	// Supports IPv4 and IPv6 addresses and CIDR notation (e.g., "10.0.0.0/8", "192.168.1.100").
	// Default: []string{"127.0.0.1/8", "::1/128"} (localhost only)
	// Set to empty slice to allow any IP (with auth still required).
	AllowedIPs []string

	// TrustProxy makes AllowedIPs use the client address from X-Forwarded-For
	// or X-Real-IP instead of the connection's remote address.
	//
	// Enable this only when pprof is behind a trusted reverse proxy that sets
	// or overwrites those headers. Otherwise clients can spoof the headers and
	// bypass the allowlist.
	//
	// Default: false
	TrustProxy bool
}

// AuthConfig holds basic authentication configuration.
// Username and Password must both be set, or both be empty to disable
// authentication. A partial config panics so an account cannot be created
// with an empty password.
type AuthConfig struct {
	// Username for basic auth
	// Default: "pprof"
	Username string

	// Password for basic auth
	// Default: auto-generated secure random password
	Password string
}

// DefaultConfig returns the default pprof configuration.
// Change this function to change system-wide defaults.
func DefaultConfig() Config {
	return Config{
		Prefix:             "/debug/pprof",
		EnableIndex:        new(true),
		EnableCmdline:      new(true),
		EnableProfile:      new(true),
		EnableSymbol:       new(true),
		EnableTrace:        new(true),
		EnableHeap:         new(true),
		EnableAllocs:       new(true),
		EnableGoroutine:    new(true),
		EnableThreadCreate: new(true),
		EnableBlock:        new(true),
		EnableMutex:        new(true),
		Auth:               nil,
		AllowedIPs:         []string{"127.0.0.1/8", "::1/128"}, // localhost only by default
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Prefix != "" {
		d.Prefix = c.Prefix
	}
	if c.EnableIndex != nil {
		d.EnableIndex = zconfig.ClonePtr(c.EnableIndex)
	}
	if c.EnableCmdline != nil {
		d.EnableCmdline = zconfig.ClonePtr(c.EnableCmdline)
	}
	if c.EnableProfile != nil {
		d.EnableProfile = zconfig.ClonePtr(c.EnableProfile)
	}
	if c.EnableSymbol != nil {
		d.EnableSymbol = zconfig.ClonePtr(c.EnableSymbol)
	}
	if c.EnableTrace != nil {
		d.EnableTrace = zconfig.ClonePtr(c.EnableTrace)
	}
	if c.EnableHeap != nil {
		d.EnableHeap = zconfig.ClonePtr(c.EnableHeap)
	}
	if c.EnableAllocs != nil {
		d.EnableAllocs = zconfig.ClonePtr(c.EnableAllocs)
	}
	if c.EnableGoroutine != nil {
		d.EnableGoroutine = zconfig.ClonePtr(c.EnableGoroutine)
	}
	if c.EnableThreadCreate != nil {
		d.EnableThreadCreate = zconfig.ClonePtr(c.EnableThreadCreate)
	}
	if c.EnableBlock != nil {
		d.EnableBlock = zconfig.ClonePtr(c.EnableBlock)
	}
	if c.EnableMutex != nil {
		d.EnableMutex = zconfig.ClonePtr(c.EnableMutex)
	}
	if c.Auth != nil {
		d.Auth = zconfig.ClonePtr(c.Auth)
	}
	if c.AllowedIPs != nil {
		d.AllowedIPs = slices.Clone(c.AllowedIPs)
	}
	d.TrustProxy = c.TrustProxy
	return d
}

// New creates and registers all pprof endpoints on the provided router.
// Uses DefaultConfig if no config is provided, or merges user config with defaults.
// Returns a PProf struct containing the configuration and actual auth credentials used.
//
// app must provide GET, POST, and Logger. [*zh.Server] implements [Router].
//
// To serve pprof on a separate admin server instead of the application server,
// use [NewHandler].
//
// See package documentation for usage examples.
func New(app Router, cfg ...Config) *PProf {
	c := resolveConfig("pprof.New", cfg)
	logger := app.Logger()
	pp := &PProf{Config: c, Auth: resolveAuth(c, logger)}
	mount(pp, logger,
		func(path string, h http.Handler) { app.GET(path, h) },
		func(path string, h http.Handler) { app.POST(path, h) },
	)
	return pp
}

// NewHandler returns an http.Handler that serves the pprof endpoints and the
// PProf instance for the resolved configuration. Use it to mount pprof on a
// separate admin server or any http.ServeMux instead of the application
// server.
//
//	handler, pp := pprof.NewHandler()
//	admin := &http.Server{Addr: "127.0.0.1:6060", Handler: handler}
//	go admin.ListenAndServe()
//
// The handler logs warnings and errors through slog.Default().
func NewHandler(cfg ...Config) (http.Handler, *PProf) {
	c := resolveConfig("pprof.NewHandler", cfg)
	logger := slog.Default()
	pp := &PProf{Config: c, Auth: resolveAuth(c, logger)}
	mux := http.NewServeMux()
	mount(pp, logger,
		func(path string, h http.Handler) { mux.Handle("GET "+path, h) },
		func(path string, h http.Handler) { mux.Handle("POST "+path, h) },
	)
	return mux, pp
}

func resolveConfig(name string, cfg []Config) Config {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig(name, cfg); ok {
		c = user.withDefaults()
	}
	c.Prefix = normalizePrefix(c.Prefix)
	return c
}

func resolveAuth(c Config, logger *slog.Logger) *AuthConfig {
	auth := c.Auth
	if auth == nil {
		password, err := generateRandomPassword()
		if err != nil {
			// Never expose profiling endpoints with a known fallback password.
			panic("pprof: failed to generate authentication password: " + err.Error())
		}
		return &AuthConfig{
			Username: "pprof",
			Password: password,
		}
	}
	if auth.Username == "" && auth.Password == "" {
		logger.Warn("pprof endpoints enabled without authentication",
			"endpoint", c.Prefix,
		)
		return nil
	}
	if auth.Username == "" || auth.Password == "" {
		panic("pprof: AuthConfig requires both Username and Password, or both empty to disable authentication")
	}
	return auth
}

func mount(pp *PProf, logger *slog.Logger, get, post func(string, http.Handler)) {
	c := pp.Config
	prefix := c.Prefix
	allowedNets := resolveAllowedIPs(c.AllowedIPs, logger)

	// Build middleware chain: IP check -> Auth -> Handler.
	wrap := func(fn http.HandlerFunc) http.Handler {
		var h http.Handler = fn
		if pp.Auth != nil {
			h = authHandler(pp.Auth, h)
		}
		if len(allowedNets) > 0 {
			h = ipCheckHandler(h, allowedNets, c.TrustProxy, logger, prefix)
		}
		return h
	}
	wrapHandler := func(h http.Handler) http.Handler {
		return wrap(h.ServeHTTP)
	}

	enabledProfiles := map[string]bool{
		"allocs":       zconfig.OrDefault(c.EnableAllocs, true),
		"block":        zconfig.OrDefault(c.EnableBlock, true),
		"goroutine":    zconfig.OrDefault(c.EnableGoroutine, true),
		"heap":         zconfig.OrDefault(c.EnableHeap, true),
		"mutex":        zconfig.OrDefault(c.EnableMutex, true),
		"threadcreate": zconfig.OrDefault(c.EnableThreadCreate, true),
	}

	if zconfig.OrDefault(c.EnableIndex, true) {
		get(joinPrefix(prefix, "/"), wrap(indexHandler(prefix, enabledProfiles)))
	}
	if zconfig.OrDefault(c.EnableCmdline, true) {
		get(joinPrefix(prefix, "/cmdline"), wrap(stdpprof.Cmdline))
	}
	if zconfig.OrDefault(c.EnableProfile, true) {
		get(joinPrefix(prefix, "/profile"), wrap(stdpprof.Profile))
	}
	if zconfig.OrDefault(c.EnableSymbol, true) {
		get(joinPrefix(prefix, "/symbol"), wrap(stdpprof.Symbol))
		post(joinPrefix(prefix, "/symbol"), wrap(stdpprof.Symbol))
	}
	if zconfig.OrDefault(c.EnableTrace, true) {
		get(joinPrefix(prefix, "/trace"), wrap(stdpprof.Trace))
	}
	if zconfig.OrDefault(c.EnableHeap, true) {
		get(joinPrefix(prefix, "/heap"), wrapHandler(stdpprof.Handler("heap")))
	}
	if zconfig.OrDefault(c.EnableAllocs, true) {
		get(joinPrefix(prefix, "/allocs"), wrapHandler(stdpprof.Handler("allocs")))
	}
	if zconfig.OrDefault(c.EnableGoroutine, true) {
		get(joinPrefix(prefix, "/goroutine"), wrapHandler(stdpprof.Handler("goroutine")))
	}
	if zconfig.OrDefault(c.EnableThreadCreate, true) {
		get(joinPrefix(prefix, "/threadcreate"), wrapHandler(stdpprof.Handler("threadcreate")))
	}
	if zconfig.OrDefault(c.EnableBlock, true) {
		get(joinPrefix(prefix, "/block"), wrapHandler(stdpprof.Handler("block")))
	}
	if zconfig.OrDefault(c.EnableMutex, true) {
		get(joinPrefix(prefix, "/mutex"), wrapHandler(stdpprof.Handler("mutex")))
	}
}

func resolveAllowedIPs(allowedIPs []string, logger *slog.Logger) []*net.IPNet {
	if allowedIPs == nil {
		allowedIPs = []string{"127.0.0.1/8", "::1/128"}
	}
	if len(allowedIPs) == 0 {
		return nil
	}
	nets, err := parseAllowedIPs(allowedIPs)
	if err != nil {
		logger.Error("failed to parse allowed IPs, falling back to localhost only",
			"error", err,
		)
		nets, _ = parseAllowedIPs([]string{"127.0.0.1/8", "::1/128"})
	}
	return nets
}

// normalizePrefix cleans a URL prefix so routes never contain double slashes.
func normalizePrefix(prefix string) string {
	return path.Clean("/" + strings.Trim(strings.TrimSpace(prefix), "/"))
}

// joinPrefix joins a normalized prefix and a suffix that starts with "/".
func joinPrefix(prefix, suffix string) string {
	if prefix == "/" {
		return suffix
	}
	return prefix + suffix
}

// indexHandler wraps standard pprof index routing so profiles disabled in the
// configuration cannot be reached through the index subtree.
func indexHandler(prefix string, enabled map[string]bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name, ok := indexProfileName(r.URL.Path, prefix)
		if !ok || (name != "" && !enabled[name]) {
			http.NotFound(w, r)
			return
		}
		if name == "" {
			stdpprof.Index(w, r)
			return
		}
		stdpprof.Handler(name).ServeHTTP(w, r)
	}
}

func indexProfileName(path, prefix string) (string, bool) {
	root := joinPrefix(prefix, "/")
	if path == prefix || path == root {
		return "", true
	}
	name, ok := strings.CutPrefix(path, root)
	if !ok {
		return "", false
	}
	return name, true
}

// randRead is a test seam for simulating entropy failures.
var randRead = rand.Read

// generateRandomPassword generates a secure random password.
func generateRandomPassword() (string, error) {
	b := make([]byte, 24)
	if _, err := randRead(b); err != nil {
		return "", fmt.Errorf("generate password: %w", err)
	}
	return base64.URLEncoding.EncodeToString(b), nil
}

// authHandler wraps a handler with basic authentication.
func authHandler(auth *AuthConfig, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !basicAuthMatches(auth, r) {
			w.Header().Set(httpx.HeaderWWWAuthenticate, `Basic realm="pprof"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// basicAuthMatches compares both credentials in constant time. Both comparisons
// always run so the timing does not reveal which field was wrong.
func basicAuthMatches(auth *AuthConfig, r *http.Request) bool {
	user, pass, ok := r.BasicAuth()
	if !ok {
		return false
	}
	userMatches := subtle.ConstantTimeCompare([]byte(user), []byte(auth.Username)) == 1
	passMatches := subtle.ConstantTimeCompare([]byte(pass), []byte(auth.Password)) == 1
	return userMatches && passMatches
}

// ipCheckHandler wraps a handler with IP allowlist checking.
func ipCheckHandler(next http.Handler, allowedNets []*net.IPNet, trustProxy bool, logger *slog.Logger, prefix string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clientIP := extractClientIP(r, trustProxy)

		if !isIPAllowed(clientIP, allowedNets) {
			logger.Warn("pprof access denied: IP not in allowlist",
				"client_ip", clientIP,
				"endpoint", prefix,
			)
			w.WriteHeader(http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// parseAllowedIPs parses a list of IP addresses or CIDR ranges.
// Returns a slice of *net.IPNet for CIDR matching.
func parseAllowedIPs(ips []string) ([]*net.IPNet, error) {
	nets := make([]*net.IPNet, 0, len(ips))
	for _, ipStr := range ips {
		ipStr = strings.TrimSpace(ipStr)
		if ipStr == "" {
			continue
		}

		// Try parsing as CIDR first
		_, ipNet, err := net.ParseCIDR(ipStr)
		if err == nil {
			nets = append(nets, ipNet)
			continue
		}

		// Try parsing as single IP
		ip := net.ParseIP(ipStr)
		if ip == nil {
			return nil, err
		}

		// Convert single IP to /32 (IPv4) or /128 (IPv6)
		var mask net.IPMask
		if ip.To4() != nil {
			mask = net.CIDRMask(32, 32)
		} else {
			mask = net.CIDRMask(128, 128)
		}
		nets = append(nets, &net.IPNet{IP: ip, Mask: mask})
	}
	return nets, nil
}

// isIPAllowed checks if the given IP is in the allowed list.
func isIPAllowed(clientIP string, allowedNets []*net.IPNet) bool {
	// Parse the client IP
	ip := net.ParseIP(clientIP)
	if ip == nil {
		return false
	}

	// Check if IP matches any allowed network
	for _, ipNet := range allowedNets {
		if ipNet.Contains(ip) {
			return true
		}
	}
	return false
}

// extractClientIP extracts the client IP from the request.
// It handles X-Forwarded-For and X-Real-IP headers when behind a proxy.
func extractClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		// Check X-Forwarded-For header (may contain multiple IPs, use the first)
		if xff := r.Header.Get(httpx.HeaderXForwardedFor); xff != "" {
			ips := strings.Split(xff, ",")
			if len(ips) > 0 {
				return strings.TrimSpace(ips[0])
			}
		}

		// Check X-Real-IP header
		if xri := r.Header.Get(httpx.HeaderXRealIP); xri != "" {
			return xri
		}
	}

	// Fall back to RemoteAddr
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		// If SplitHostPort fails, RemoteAddr might not have a port
		return r.RemoteAddr
	}
	return host
}
