package reverseproxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
)

// reverseProxy manages the proxy state including load balancing
type reverseProxy struct {
	cfg        Config
	backends   []*backend
	current    atomic.Uint64 // for round-robin
	transport  http.RoundTripper
	cancelFunc context.CancelFunc // For stopping health checks on shutdown
	rewrites   []compiledRewrite
}

// compiledRewrite is a RewriteRule with its glob pattern compiled once.
type compiledRewrite struct {
	re          *regexp.Regexp
	replacement string
}

// proxyResponseRecorder wraps http.ResponseWriter to capture status code.
//
// It embeds rwutil.ResponseWriter so optional interfaces (Flusher, Hijacker,
// Pusher, io.ReaderFrom) and Unwrap keep working. httputil.ReverseProxy uses
// Hijack for protocol upgrades such as WebSockets and Flush for streaming.
type proxyResponseRecorder struct {
	*rwutil.ResponseWriter
	statusCode int
}

func (rec *proxyResponseRecorder) WriteHeader(code int) {
	rec.statusCode = code
	rec.ResponseWriter.WriteHeader(code)
}

// backend represents a single upstream with health tracking
type backend struct {
	Backend
	targetURL   *url.URL
	activeConns atomic.Int64
	healthy     atomic.Int32
	proxy       *httputil.ReverseProxy
}

// New creates a reverse proxy middleware with the provided configuration
// It returns the middleware handler and a cleanup function to stop health checks.
// The cleanup function should be called on server shutdown to prevent goroutine leaks.
func New(cfg Config) (func(http.Handler) http.Handler, func()) {
	cfg = cfg.clone()
	rp := &reverseProxy{
		cfg:       cfg,
		transport: cfg.Transport,
	}

	if rp.transport == nil {
		rp.transport = http.DefaultTransport
	}

	if cfg.Target != "" {
		// Single target mode
		rp.initBackend(cfg.Target, 1, true)
	} else if len(cfg.Targets) > 0 {
		// Load balancer mode
		for _, b := range cfg.Targets {
			weight := b.Weight
			if weight <= 0 {
				weight = 1
			}
			rp.initBackend(b.Target, weight, zconfig.OrDefault(b.Healthy, true))
		}
	} else {
		panic("reverse proxy: Target or Targets is required")
	}

	for _, rule := range cfg.Rewrites {
		re, err := compileRewritePattern(rule.Pattern)
		if err != nil {
			panic("reverse proxy: invalid rewrite pattern: " + err.Error())
		}
		rp.rewrites = append(rp.rewrites, compiledRewrite{
			re:          re,
			replacement: rule.Replacement,
		})
	}

	if cfg.HealthCheckInterval > 0 {
		ctx, cancel := context.WithCancel(context.Background())
		rp.cancelFunc = cancel
		go rp.healthCheckLoop(ctx)
	}

	cleanup := func() {
		if rp.cancelFunc != nil {
			rp.cancelFunc()
		}
	}

	mwutil.ValidatePathConfig(cfg.ExcludedPaths, cfg.IncludedPaths, "ReverseProxy")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			if !mwutil.ShouldProcessRequest(r, cfg.IncludedPaths, cfg.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			b := rp.selectBackend()
			if b == nil {
				if cfg.FallbackHandler != nil {
					cfg.FallbackHandler.ServeHTTP(w, r)
				} else {
					rp.handleError(w, r, http.ErrHandlerTimeout)
				}
				return
			}

			if cfg.LoadBalancer == LeastConnections {
				b.activeConns.Add(1)
				defer b.activeConns.Add(-1)
			}

			rec := &proxyResponseRecorder{
				ResponseWriter: rwutil.NewResponseWriter(w),
				statusCode:     http.StatusOK,
			}
			start := time.Now()

			b.proxy.ServeHTTP(rec, r)

			duration := time.Since(start).Seconds()
			reg.Counter("proxy_requests_total", "target", "status").WithLabelValues(b.Target, strconv.Itoa(rec.statusCode)).Inc()
			reg.Histogram("proxy_request_duration_seconds", []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}, "target").WithLabelValues(b.Target).Observe(duration)
		})
	}, cleanup
}

// initBackend initializes a single backend
func (rp *reverseProxy) initBackend(target string, weight int, healthy bool) {
	targetURL, err := url.Parse(target)
	if err != nil {
		panic("reverse proxy: invalid target URL: " + err.Error())
	}

	// Build the proxy directly with Rewrite instead of starting from
	// httputil.NewSingleHostReverseProxy, which sets the now-deprecated
	// Director function and would have to be cleared again.
	proxy := &httputil.ReverseProxy{}
	proxy.Transport = rp.transport
	proxy.FlushInterval = rp.cfg.FlushInterval

	if rp.cfg.ErrorHandler != nil {
		proxy.ErrorHandler = rp.cfg.ErrorHandler
	} else {
		proxy.ErrorHandler = rp.defaultErrorHandler
	}

	if rp.cfg.ModifyResponse != nil {
		proxy.ModifyResponse = rp.cfg.ModifyResponse
	}

	proxy.Rewrite = func(r *httputil.ProxyRequest) {
		r.SetURL(targetURL)
		if zconfig.OrDefault(rp.cfg.ForwardHeaders, true) {
			r.SetXForwarded()
		}
		// Preserve query parameters from original request
		if r.In.URL.RawQuery != "" {
			r.Out.URL.RawQuery = r.In.URL.RawQuery
		}
		rp.applyModifications(r.Out)
	}

	b := &backend{
		Target:    target,
		Weight:    weight,
		targetURL: targetURL,
		proxy:     proxy,
	}
	if healthy {
		b.healthy.Store(1)
	}
	rp.backends = append(rp.backends, b)
}

// selectBackend chooses a backend based on the load balancer algorithm
func (rp *reverseProxy) selectBackend() *backend {
	switch rp.cfg.LoadBalancer {
	case RoundRobin:
		return rp.roundRobin()
	case Random:
		return rp.random()
	case LeastConnections:
		return rp.leastConnections()
	default:
		return rp.roundRobin()
	}
}

// roundRobin selects backends in order
func (rp *reverseProxy) roundRobin() *backend {
	healthy := rp.healthyBackends()
	if len(healthy) == 0 {
		return nil
	}
	next := rp.current.Add(1) - 1
	return healthy[int(next)%len(healthy)]
}

// random selects a random healthy backend
func (rp *reverseProxy) random() *backend {
	healthy := rp.healthyBackends()
	if len(healthy) == 0 {
		return nil
	}
	// Simple pseudo-random: use current timestamp nanos
	idx := time.Now().UnixNano() % int64(len(healthy))
	return healthy[idx]
}

// leastConnections selects backend with fewest active connections
func (rp *reverseProxy) leastConnections() *backend {
	healthy := rp.healthyBackends()
	if len(healthy) == 0 {
		return nil
	}
	var selected *backend
	var minConns int64 = -1
	for _, b := range healthy {
		conns := b.activeConns.Load()
		if minConns == -1 || conns < minConns {
			selected = b
			minConns = conns
		}
	}
	return selected
}

// healthyBackends returns only healthy backends
func (rp *reverseProxy) healthyBackends() []*backend {
	var healthy []*backend
	for _, b := range rp.backends {
		if b.healthy.Load() == 1 {
			healthy = append(healthy, b)
		}
	}
	return healthy
}

// applyModifications applies all configured modifications to the request
func (rp *reverseProxy) applyModifications(r *http.Request) {
	cfg := rp.cfg

	if cfg.StripPrefix != "" {
		r.URL.Path = strings.TrimPrefix(r.URL.Path, cfg.StripPrefix)
		if r.URL.RawPath != "" {
			r.URL.RawPath = strings.TrimPrefix(r.URL.RawPath, cfg.StripPrefix)
		}
		if r.URL.Path == "" {
			r.URL.Path = "/"
		}
	}

	if cfg.AddPrefix != "" {
		r.URL.Path = cfg.AddPrefix + r.URL.Path
		if r.URL.RawPath != "" {
			r.URL.RawPath = cfg.AddPrefix + r.URL.RawPath
		}
	}

	for _, rule := range rp.rewrites {
		if rule.re.MatchString(r.URL.Path) {
			r.URL.Path = rule.replace(r.URL.Path)
			if r.URL.RawPath != "" {
				r.URL.RawPath = rule.replace(r.URL.RawPath)
			}
			break
		}
	}

	for _, header := range cfg.RemoveHeaders {
		r.Header.Del(header)
	}

	for key, value := range cfg.SetHeaders {
		r.Header.Set(key, value)
	}

	// X-Forwarded-* headers are set by ProxyRequest.SetXForwarded in Rewrite
	// when ForwardHeaders is enabled. Do not append them again here; doing so
	// would duplicate the client IP in X-Forwarded-For.

	if cfg.ModifyRequest != nil {
		cfg.ModifyRequest(r)
	}
}

// compileRewritePattern converts a glob into a regular expression with a
// capture group for each * and ? wildcard, so $1, $2, ... replacements work.
// Unlike path.Match, * spans path separators, so "/api/v1/*" also matches
// nested paths such as "/api/v1/users/42".
func compileRewritePattern(pattern string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteByte('^')

	// Iterate runes, not bytes, so non-ASCII literals are quoted correctly.
	runes := []rune(pattern)
	for i := 0; i < len(runes); i++ {
		switch runes[i] {
		case '*':
			b.WriteString(`(.*)`)
		case '?':
			b.WriteString(`([^/])`)
		case '[':
			i++
			if i >= len(runes) {
				return nil, errors.New("unterminated character class")
			}
			b.WriteByte('[')
			if runes[i] == '^' || runes[i] == '!' {
				b.WriteByte('^')
				i++
			}
			for ; i < len(runes) && runes[i] != ']'; i++ {
				if runes[i] == '\\' && i+1 < len(runes) {
					i++
					b.WriteString(regexp.QuoteMeta(string(runes[i])))
					continue
				}
				if runes[i] == '\\' {
					b.WriteByte('\\')
				}
				b.WriteRune(runes[i])
			}
			if i >= len(runes) {
				return nil, errors.New("unterminated character class")
			}
			b.WriteByte(']')
		case '\\':
			if i+1 >= len(runes) {
				return nil, errors.New("trailing escape")
			}
			i++
			b.WriteString(regexp.QuoteMeta(string(runes[i])))
		default:
			b.WriteString(regexp.QuoteMeta(string(runes[i])))
		}
	}

	b.WriteByte('$')
	return regexp.Compile(b.String())
}

// replace applies the rule's replacement to s. Capture references are expanded
// as $1, $2, ${1}, ...; a following identifier character is treated as literal
// text, so "/static/$1_cache" means capture 1 followed by "_cache". "$$"
// produces a literal '$'.
func (r compiledRewrite) replace(s string) string {
	match := r.re.FindStringSubmatchIndex(s)
	if match == nil {
		return s
	}

	var b strings.Builder
	template := r.replacement
	for i := 0; i < len(template); {
		if template[i] != '$' {
			b.WriteByte(template[i])
			i++
			continue
		}
		if i+1 < len(template) && template[i+1] == '$' {
			b.WriteByte('$')
			i += 2
			continue
		}

		j := i + 1
		braced := j < len(template) && template[j] == '{'
		if braced {
			j++
		}
		start := j
		for j < len(template) && template[j] >= '0' && template[j] <= '9' {
			j++
		}
		if j == start || (braced && (j >= len(template) || template[j] != '}')) {
			b.WriteByte('$')
			i++
			continue
		}

		group, _ := strconv.Atoi(template[start:j])
		if group*2+1 < len(match) && match[group*2] >= 0 {
			b.WriteString(s[match[group*2]:match[group*2+1]])
		}
		if braced {
			j++ // consume '}'
		}
		i = j
	}
	return b.String()
}

// healthCheckURL joins a backend target URL with the configured health path,
// preserving any path prefix on the target.
func healthCheckURL(target *url.URL, healthPath string) (string, error) {
	ref, err := url.Parse(healthPath)
	if err != nil {
		return "", err
	}
	u := *target
	u.Path = strings.TrimRight(target.Path, "/") + "/" + strings.TrimLeft(ref.Path, "/")
	u.RawPath = ""
	u.RawQuery = ref.RawQuery
	return u.String(), nil
}

// healthCheckLoop periodically checks backend health
func (rp *reverseProxy) healthCheckLoop(ctx context.Context) {
	ticker := time.NewTicker(rp.cfg.HealthCheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			rp.checkHealth(ctx)
		case <-ctx.Done():
			return
		}
	}
}

// checkHealth performs health checks on all backends
func (rp *reverseProxy) checkHealth(ctx context.Context) {
	var wg sync.WaitGroup
	for _, b := range rp.backends {
		wg.Add(1)
		go func(be *backend) {
			defer wg.Done()
			healthy := rp.checkBackendHealth(ctx, be)
			// Don't update health status if context was cancelled (e.g., during shutdown)
			if ctx.Err() != nil {
				return
			}
			if healthy {
				be.healthy.Store(1)
			} else {
				be.healthy.Store(0)
			}
		}(b)
	}
	wg.Wait()
}

// checkBackendHealth checks a single backend
func (rp *reverseProxy) checkBackendHealth(ctx context.Context, b *backend) bool {
	client := &http.Client{
		Timeout:   rp.cfg.HealthCheckTimeout,
		Transport: rp.transport,
	}

	healthURL, err := healthCheckURL(b.targetURL, rp.cfg.HealthCheckPath)
	if err != nil {
		return false
	}
	reqCtx, cancel := healthCheckContext(ctx, rp.cfg.HealthCheckTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, healthURL, nil)
	if err != nil {
		return false
	}

	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()

	return resp.StatusCode < 500
}

// healthCheckContext bounds a health check request by timeout when timeout is
// positive. A zero or negative timeout means no deadline: the check is bounded
// only by the parent context. Applying context.WithTimeout with a zero timeout
// would create an already-expired context and mark every backend unhealthy.
func healthCheckContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout > 0 {
		return context.WithTimeout(ctx, timeout)
	}
	return ctx, func() {}
}

// handleError handles proxy errors
func (rp *reverseProxy) handleError(w http.ResponseWriter, r *http.Request, err error) {
	if rp.cfg.ErrorHandler != nil {
		rp.cfg.ErrorHandler(w, r, err)
	} else {
		rp.defaultErrorHandler(w, r, err)
	}
}

// defaultErrorHandler handles proxy errors
func (rp *reverseProxy) defaultErrorHandler(w http.ResponseWriter, r *http.Request, err error) {
	w.WriteHeader(http.StatusBadGateway)
	_, _ = w.Write([]byte("Bad Gateway"))
}
