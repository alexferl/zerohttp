package reverseproxy

import (
	"context"
	"errors"
	"math/rand/v2"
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
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// ErrNoHealthyBackend is passed to the error handler when no backend is
// currently healthy.
var ErrNoHealthyBackend = errors.New("reverse proxy: no healthy backend")

// Proxy is a reverse proxy middleware with load balancing and optional
// background health checking.
type Proxy struct {
	cfg          Config
	backends     []*backend
	transport    http.RoundTripper
	healthClient *http.Client
	cancelFunc   context.CancelFunc
	rewrites     []compiledRewrite

	selectMu sync.Mutex
	randIntN func(int) int

	healthWG  sync.WaitGroup
	closeOnce sync.Once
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
	if !rwutil.IsInformational(code) {
		rec.statusCode = code
	}
	rec.ResponseWriter.WriteHeader(code)
}

// backend represents a single upstream with health tracking
type backend struct {
	Backend
	targetURL     *url.URL
	metricTarget  string
	currentWeight int // protected by Proxy.selectMu
	activeConns   atomic.Int64
	healthy       atomic.Int32
	proxy         *httputil.ReverseProxy
}

// New creates reverse proxy middleware with the provided configuration.
//
// Use [NewProxy] when background health checks are enabled so that they can be
// stopped on shutdown. New starts health checks for the lifetime of the
// process.
func New(cfg ...Config) func(http.Handler) http.Handler {
	return NewProxy(cfg...).Handler
}

// NewProxy creates a reverse proxy and starts background health checks when
// Config.HealthCheckInterval is positive. Call Close on shutdown to stop them.
// NewProxy panics when the configuration or target URLs are invalid.
func NewProxy(cfg ...Config) *Proxy {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("reverseproxy.New", cfg); ok {
		c = user.withDefaults()
	}
	validateConfig(c)
	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "ReverseProxy")

	p := &Proxy{
		cfg:       c,
		transport: c.Transport,
		randIntN:  rand.IntN,
	}
	if p.transport == nil {
		p.transport = http.DefaultTransport
	}
	p.healthClient = &http.Client{Transport: p.transport}

	if c.Target != "" {
		// Single target mode
		p.initBackend(c.Target, 1, true)
	} else {
		// Load balancer mode
		for _, b := range c.Targets {
			weight := b.Weight
			if weight <= 0 {
				weight = 1
			}
			p.initBackend(b.Target, weight, zconfig.OrDefault(b.Healthy, true))
		}
	}

	for _, rule := range c.Rewrites {
		re, err := compileRewritePattern(rule.Pattern)
		if err != nil {
			panic("reverse proxy: invalid rewrite pattern: " + err.Error())
		}
		p.rewrites = append(p.rewrites, compiledRewrite{
			re:          re,
			replacement: rule.Replacement,
		})
	}

	// Start health checks last, after every operation that can panic.
	if c.HealthCheckInterval > 0 {
		ctx, cancel := context.WithCancel(context.Background())
		p.cancelFunc = cancel
		p.healthWG.Go(func() {
			p.healthCheckLoop(ctx)
		})
	}

	return p
}

// Close stops background health checks and waits for in-flight checks to
// finish. It is safe to call multiple times.
func (p *Proxy) Close() error {
	p.closeOnce.Do(func() {
		if p.cancelFunc != nil {
			p.cancelFunc()
		}
		p.healthWG.Wait()
	})
	return nil
}

// Handler returns the reverse proxy middleware.
func (p *Proxy) Handler(next http.Handler) http.Handler {
	cfg := p.cfg
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

		if !mwutil.ShouldProcessRequest(r, cfg.IncludedPaths, cfg.ExcludedPaths) {
			next.ServeHTTP(w, r)
			return
		}

		b := p.selectBackend()
		if b == nil {
			if cfg.FallbackHandler != nil {
				cfg.FallbackHandler.ServeHTTP(w, r)
			} else {
				p.handleError(w, r, ErrNoHealthyBackend)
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
		reg.Counter("proxy_requests_total", "target", "status").WithLabelValues(b.metricTarget, strconv.Itoa(rec.statusCode)).Inc()
		reg.Histogram("proxy_request_duration_seconds", []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}, "target").WithLabelValues(b.metricTarget).Observe(duration)
	})
}

// initBackend initializes a single backend
func (p *Proxy) initBackend(target string, weight int, healthy bool) {
	targetURL, err := url.Parse(target)
	if err != nil {
		panic("reverse proxy: invalid target URL: " + err.Error())
	}

	// Build the proxy directly with Rewrite instead of starting from
	// httputil.NewSingleHostReverseProxy, which sets the now-deprecated
	// Director function and would have to be cleared again.
	proxy := &httputil.ReverseProxy{}
	proxy.Transport = p.transport
	proxy.FlushInterval = p.cfg.FlushInterval

	if p.cfg.ErrorHandler != nil {
		proxy.ErrorHandler = p.cfg.ErrorHandler
	} else {
		proxy.ErrorHandler = p.defaultErrorHandler
	}

	if p.cfg.ModifyResponse != nil {
		proxy.ModifyResponse = p.cfg.ModifyResponse
	}

	proxy.Rewrite = func(r *httputil.ProxyRequest) {
		r.SetURL(targetURL)
		if zconfig.OrDefault(p.cfg.ForwardHeaders, true) {
			r.SetXForwarded()
		}
		// Preserve query parameters from original request
		if r.In.URL.RawQuery != "" {
			r.Out.URL.RawQuery = r.In.URL.RawQuery
		}
		p.applyModifications(r.Out)
	}

	b := &backend{
		Target:       target,
		Weight:       weight,
		targetURL:    targetURL,
		metricTarget: metricTarget(targetURL),
		proxy:        proxy,
	}
	if healthy {
		b.healthy.Store(1)
	}
	p.backends = append(p.backends, b)
}

// selectBackend chooses a backend based on the load balancer algorithm
func (p *Proxy) selectBackend() *backend {
	switch p.cfg.LoadBalancer {
	case Random:
		return p.weightedRandom()
	case LeastConnections:
		return p.leastConnections()
	default:
		return p.weightedRoundRobin()
	}
}

// weightedRoundRobin selects a healthy backend in proportion to its weight.
// It uses smooth weighted round-robin, so the sequence is spread out instead
// of sending all of a heavy backend's requests consecutively.
func (p *Proxy) weightedRoundRobin() *backend {
	p.selectMu.Lock()
	defer p.selectMu.Unlock()

	total := 0
	var selected *backend
	for _, b := range p.backends {
		if b.healthy.Load() != 1 {
			continue
		}
		b.currentWeight += b.Weight
		total += b.Weight
		if selected == nil || b.currentWeight > selected.currentWeight {
			selected = b
		}
	}
	if selected == nil {
		return nil
	}
	selected.currentWeight -= total
	return selected
}

// weightedRandom selects a healthy backend with probability proportional to
// its weight.
func (p *Proxy) weightedRandom() *backend {
	total := 0
	for _, b := range p.backends {
		if b.healthy.Load() == 1 {
			total += b.Weight
		}
	}
	if total <= 0 {
		return nil
	}

	n := p.randIntN(total)
	for _, b := range p.backends {
		if b.healthy.Load() != 1 {
			continue
		}
		if n < b.Weight {
			return b
		}
		n -= b.Weight
	}
	return nil
}

// leastConnections selects the healthy backend with the fewest active
// connections relative to its weight.
func (p *Proxy) leastConnections() *backend {
	var selected *backend
	var bestScore float64
	for _, b := range p.backends {
		if b.healthy.Load() != 1 {
			continue
		}
		score := float64(b.activeConns.Load()) / float64(b.Weight)
		if selected == nil || score < bestScore {
			selected = b
			bestScore = score
		}
	}
	return selected
}

// metricTarget returns the target URL without userinfo so credentials do not
// reach metric labels.
func metricTarget(target *url.URL) string {
	sanitized := *target
	sanitized.User = nil
	sanitized.Fragment = ""
	return sanitized.String()
}

// applyModifications applies all configured modifications to the request
func (p *Proxy) applyModifications(r *http.Request) {
	cfg := p.cfg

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

	for _, rule := range p.rewrites {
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
func (p *Proxy) healthCheckLoop(ctx context.Context) {
	ticker := time.NewTicker(p.cfg.HealthCheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			p.checkHealth(ctx)
		case <-ctx.Done():
			return
		}
	}
}

// checkHealth performs health checks on all backends
func (p *Proxy) checkHealth(ctx context.Context) {
	var wg sync.WaitGroup
	for _, b := range p.backends {
		wg.Add(1)
		go func(be *backend) {
			defer wg.Done()
			healthy := p.checkBackendHealth(ctx, be)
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
func (p *Proxy) checkBackendHealth(ctx context.Context, b *backend) bool {
	healthURL, err := healthCheckURL(b.targetURL, p.cfg.HealthCheckPath)
	if err != nil {
		return false
	}
	reqCtx, cancel := healthCheckContext(ctx, p.cfg.HealthCheckTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, healthURL, nil)
	if err != nil {
		return false
	}

	resp, err := p.healthClient.Do(req)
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
func (p *Proxy) handleError(w http.ResponseWriter, r *http.Request, err error) {
	if p.cfg.ErrorHandler != nil {
		p.cfg.ErrorHandler(w, r, err)
	} else {
		p.defaultErrorHandler(w, r, err)
	}
}

// defaultErrorHandler handles proxy errors with a Problem Details response.
func (p *Proxy) defaultErrorHandler(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusBadGateway
	detail := "Bad Gateway"
	if errors.Is(err, ErrNoHealthyBackend) {
		status = http.StatusServiceUnavailable
		detail = "Service Unavailable"
	}
	_ = problem.NewDetail(status, detail).RenderAuto(w, r) // Best effort
}
