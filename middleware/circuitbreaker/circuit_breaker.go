package circuitbreaker

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"sync"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// CircuitState represents the state of the circuit breaker
type CircuitState int

const (
	StateClosed CircuitState = iota
	StateOpen
	StateHalfOpen
)

// circuit represents a single circuit breaker instance
type circuit struct {
	state            CircuitState
	failureCount     int
	successCount     int
	halfOpenInFlight int // Number of requests currently in flight in half-open state
	inFlight         int // Number of requests currently admitted by this circuit
	stateGeneration  uint64
	lastFailureTime  time.Time
	mu               sync.RWMutex
	config           Config
}

// admission describes the state that admitted a request. Results are only
// applied if the circuit is still in that state and generation, so a result
// from an earlier state or probe period cannot affect a later one.
type admission struct {
	allowed    bool
	state      CircuitState
	generation uint64
}

// Breaker is a circuit breaker middleware with observable per-key state.
// Use [NewBreaker] to create one and pass [Breaker.Handler] to the router.
type Breaker struct {
	circuits map[string]*circuit
	config   Config
	maxKeys  int

	// closedKeys is a FIFO of keys that were evictable (closed and idle) when
	// queued. Entries can go stale when a circuit opens or admits a request;
	// they are skipped and re-added when the circuit becomes evictable again.
	closedKeys   []string
	closedHead   int
	closedSet    map[string]struct{}
	metricLabels *metricLabelNamer

	mu sync.RWMutex
}

// New creates a circuit breaker middleware with the provided configuration.
//
// Use [NewBreaker] instead when the circuit state must be inspected or reset.
func New(cfg ...Config) func(http.Handler) http.Handler {
	return NewBreaker(cfg...).Handler
}

// NewBreaker creates a circuit breaker middleware whose per-key state can be
// inspected with [Breaker.GetState] and reset with [Breaker.Reset].
func NewBreaker(cfg ...Config) *Breaker {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("circuitbreaker.New", cfg); ok {
		c = user.withDefaults()
	}

	validateConfig(c)
	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "circuitbreaker")

	return &Breaker{
		circuits:     make(map[string]*circuit),
		config:       c,
		maxKeys:      max(zconfig.OrDefault(c.MaxKeys, DefaultMaxKeys), 0),
		closedSet:    make(map[string]struct{}),
		metricLabels: newMetricLabelNamer(),
	}
}

// validateConfig rejects values that would make circuit state meaningless.
func validateConfig(c Config) {
	if c.FailureThreshold <= 0 {
		panic("circuitbreaker: failure threshold must be positive")
	}
	if c.RecoveryTimeout <= 0 {
		panic("circuitbreaker: recovery timeout must be positive")
	}
	if c.SuccessThreshold <= 0 {
		panic("circuitbreaker: success threshold must be positive")
	}
	if c.MaxHalfOpenRequests <= 0 {
		panic("circuitbreaker: max half-open requests must be positive")
	}
	if c.MaxKeys != nil && *c.MaxKeys < 0 {
		panic("circuitbreaker: max keys must not be negative")
	}
	if c.OpenStatusCode < http.StatusBadRequest || c.OpenStatusCode > 599 {
		panic("circuitbreaker: open status code must be in the 400-599 range")
	}
}

// Handler returns the circuit breaker middleware.
func (b *Breaker) Handler(next http.Handler) http.Handler {
	c := b.config
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

		if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
			next.ServeHTTP(w, r)
			return
		}

		key := c.KeyExtractor(r)
		label := b.metricLabels.label(key)

		circ, adm := b.acquire(key)
		if circ == nil {
			// The table is full of open, half-open, or in-use circuits. Do not
			// evict live state; reject the new key instead.
			reg.Gauge("circuit_breaker_state", "key").WithLabelValues(label).Set(float64(StateOpen))
			b.reject(w, r, reg, label)
			return
		}

		reg.Gauge("circuit_breaker_state", "key").WithLabelValues(label).Set(float64(circ.getState()))

		if !adm.allowed {
			b.reject(w, r, reg, label)
			return
		}

		wrapped := rwutil.NewResponseWriter(w)

		// Record a failure if the handler panics. The deferred call runs
		// before the panic reaches the recover middleware, so half-open
		// probes are released instead of blocking future probes forever.
		completed := false
		defer func() {
			if completed {
				return
			}
			p := recover()
			if p == http.ErrAbortHandler {
				// A client abort carries no verdict about the backend, so
				// it is not a failure. It still releases the probe slot it
				// was admitted into.
				circ.releaseProbe(adm)
			} else {
				circ.recordResult(r, http.StatusInternalServerError, reg, label, adm)
			}
			b.markEvictable(key, circ)
			if p != nil {
				panic(p)
			}
		}()

		next.ServeHTTP(wrapped, r)
		completed = true
		circ.recordResult(r, wrapped.StatusCode(), reg, label, adm)
		b.markEvictable(key, circ)
	})
}

func (b *Breaker) reject(w http.ResponseWriter, r *http.Request, reg metrics.Registry, label string) {
	reg.Counter("circuit_breaker_requests_total", "key", "result").WithLabelValues(label, "rejected").Inc()
	detail := problem.NewDetail(b.config.OpenStatusCode, b.config.OpenMessage)
	_ = detail.RenderAuto(w, r) // Best effort - client may have disconnected
}

// acquire returns the circuit for key together with an admission decision,
// creating the circuit when needed. Lookup and admission happen under the same
// lock, so an idle circuit cannot be evicted between the two. It returns a nil
// circuit when the table is full and no evictable circuit is available; the
// caller must not evict live state to make room.
func (b *Breaker) acquire(key string) (*circuit, admission) {
	// Fast path: the circuit exists, so hold the read lock across admission.
	// Eviction needs the write lock and cannot run concurrently.
	b.mu.RLock()
	if c, exists := b.circuits[key]; exists {
		adm := c.admit()
		b.mu.RUnlock()
		return c, adm
	}
	b.mu.RUnlock()

	b.mu.Lock()
	defer b.mu.Unlock()

	// Double-check after acquiring the write lock.
	if c, exists := b.circuits[key]; exists {
		return c, c.admit()
	}
	if b.maxKeys > 0 && len(b.circuits) >= b.maxKeys && !b.evictClosedLocked() {
		return nil, admission{}
	}

	c := &circuit{
		state:  StateClosed,
		config: b.config,
	}
	b.circuits[key] = c
	return c, c.admit()
}

// getCircuit gets or creates a circuit breaker for the given key without
// admitting a request. It is used by tests and benchmarks to set up state.
func (b *Breaker) getCircuit(key string) *circuit {
	b.mu.Lock()
	defer b.mu.Unlock()

	if c, exists := b.circuits[key]; exists {
		return c
	}
	if b.maxKeys > 0 && len(b.circuits) >= b.maxKeys && !b.evictClosedLocked() {
		return nil
	}

	c := &circuit{
		state:  StateClosed,
		config: b.config,
	}
	b.circuits[key] = c
	b.markEvictableLocked(key)
	return c
}

// evictClosedLocked removes one circuit that is closed and has no requests in
// flight. Open and half-open circuits are never evicted because that would
// silently restore traffic to a failing backend. The caller must hold b.mu.
func (b *Breaker) evictClosedLocked() bool {
	for b.closedHead < len(b.closedKeys) {
		key := b.closedKeys[b.closedHead]
		b.closedHead++

		if c, ok := b.circuits[key]; ok && c.evictable() {
			delete(b.circuits, key)
			delete(b.closedSet, key)
			if b.closedHead == len(b.closedKeys) {
				b.closedKeys = b.closedKeys[:0]
				b.closedHead = 0
			}
			return true
		}

		// The circuit was evicted, opened, or is busy. Drop the stale queue
		// entry; it is re-added when the circuit becomes evictable again.
		delete(b.closedSet, key)
	}

	b.closedKeys = b.closedKeys[:0]
	b.closedHead = 0
	return false
}

// markEvictable queues a circuit for eviction when it is closed and idle.
func (b *Breaker) markEvictable(key string, c *circuit) {
	if !c.evictable() {
		return
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if current, ok := b.circuits[key]; ok && current == c {
		b.markEvictableLocked(key)
	}
}

// markEvictableLocked adds key to the closed queue unless it is already
// present. The caller must hold b.mu.
func (b *Breaker) markEvictableLocked(key string) {
	if _, ok := b.closedSet[key]; ok {
		return
	}
	b.closedSet[key] = struct{}{}
	b.closedKeys = append(b.closedKeys, key)
}

// getState returns the current state of the circuit.
func (c *circuit) getState() CircuitState {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.state
}

// evictable reports whether the circuit is closed with no in-flight requests.
func (c *circuit) evictable() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.state == StateClosed && c.inFlight == 0
}

// admit decides whether a request may proceed and records the state that
// admitted it. For half-open state, admission consumes a probe slot.
func (c *circuit) admit() admission {
	c.mu.Lock()
	defer c.mu.Unlock()

	switch c.state {
	case StateClosed:
		c.inFlight++
		return admission{
			allowed:    true,
			state:      StateClosed,
			generation: c.stateGeneration,
		}
	case StateOpen:
		// Check if we should transition to half-open. The transition request
		// itself is a probe, so count it as in flight.
		if time.Since(c.lastFailureTime) >= c.config.RecoveryTimeout {
			c.state = StateHalfOpen
			c.stateGeneration++
			c.successCount = 0
			c.halfOpenInFlight = 1
			c.inFlight++
			return admission{
				allowed:    true,
				state:      StateHalfOpen,
				generation: c.stateGeneration,
			}
		}
		return admission{}
	case StateHalfOpen:
		// Check if we've reached the max concurrent requests limit
		if c.halfOpenInFlight >= c.config.MaxHalfOpenRequests {
			return admission{} // Treat as open (reject request)
		}
		c.halfOpenInFlight++
		c.inFlight++
		return admission{
			allowed:    true,
			state:      StateHalfOpen,
			generation: c.stateGeneration,
		}
	}

	return admission{}
}

// releaseProbe releases the resources held by a probe that produced no result,
// such as an aborted request. The half-open slot belongs to the admission
// generation so a late abort cannot release a slot from a later probe period.
func (c *circuit) releaseProbe(adm admission) {
	if !adm.allowed {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.inFlight > 0 {
		c.inFlight--
	}
	if adm.state == StateHalfOpen && c.state == StateHalfOpen &&
		c.stateGeneration == adm.generation && c.halfOpenInFlight > 0 {
		c.halfOpenInFlight--
	}
}

// recordResult records the result of a request and updates circuit state.
// Results are attributed to the state that admitted the request, never to the
// current state, so late results cannot trip or close the circuit early.
// label is the bounded, hashed metric label for the circuit key.
func (c *circuit) recordResult(r *http.Request, statusCode int, reg metrics.Registry, label string, adm admission) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// inFlight tracks live requests across state transitions, so it is
	// released even when the result belongs to an earlier generation.
	if c.inFlight > 0 {
		c.inFlight--
	}

	// Ignore results from a state or generation that has already ended.
	if c.state != adm.state || c.stateGeneration != adm.generation {
		return
	}

	isFailure := c.config.IsFailure(r, statusCode)

	switch adm.state {
	case StateClosed:
		if isFailure {
			c.failureCount++
			reg.Counter("circuit_breaker_failures_total", "key").WithLabelValues(label).Inc()
			if c.failureCount >= c.config.FailureThreshold {
				c.state = StateOpen
				c.stateGeneration++
				c.lastFailureTime = time.Now()
				reg.Counter("circuit_breaker_trips_total", "key").WithLabelValues(label).Inc()
			}
		} else {
			c.failureCount = 0
		}
		reg.Counter("circuit_breaker_requests_total", "key", "result").WithLabelValues(label, "allowed").Inc()

	case StateHalfOpen:
		// Decrement in-flight counter when request completes.
		if c.halfOpenInFlight > 0 {
			c.halfOpenInFlight--
		}

		if isFailure {
			c.state = StateOpen
			c.stateGeneration++
			c.lastFailureTime = time.Now()
			c.failureCount++
			c.successCount = 0
			c.halfOpenInFlight = 0
			reg.Counter("circuit_breaker_failures_total", "key").WithLabelValues(label).Inc()
			reg.Counter("circuit_breaker_trips_total", "key").WithLabelValues(label).Inc()
			reg.Counter("circuit_breaker_requests_total", "key", "result").WithLabelValues(label, "rejected").Inc()
		} else {
			c.successCount++
			if c.successCount >= c.config.SuccessThreshold {
				c.state = StateClosed
				c.stateGeneration++
				c.failureCount = 0
				c.successCount = 0
				c.halfOpenInFlight = 0
			}
			reg.Counter("circuit_breaker_requests_total", "key", "result").WithLabelValues(label, "allowed").Inc()
		}
	}
}

// GetState returns the current state of a circuit (for monitoring). Unknown
// keys report StateClosed, which is how they would start.
func (b *Breaker) GetState(key string) CircuitState {
	b.mu.RLock()
	c, exists := b.circuits[key]
	b.mu.RUnlock()

	if !exists {
		return StateClosed
	}
	return c.getState()
}

// Reset manually resets a circuit breaker to closed (for admin operations).
// It does not affect requests already in flight.
func (b *Breaker) Reset(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	c, exists := b.circuits[key]
	if !exists {
		return
	}

	c.mu.Lock()
	c.state = StateClosed
	c.stateGeneration++
	c.failureCount = 0
	c.successCount = 0
	c.halfOpenInFlight = 0
	c.mu.Unlock()

	b.markEvictableLocked(key)
}

const (
	metricLabelLimit = 1000
	metricOtherLabel = "other"
)

// metricLabelNamer maps raw circuit keys to bounded, hashed metric labels.
type metricLabelNamer struct {
	mu   sync.Mutex
	seen map[string]struct{}
}

func newMetricLabelNamer() *metricLabelNamer {
	return &metricLabelNamer{seen: make(map[string]struct{})}
}

func (n *metricLabelNamer) label(key string) string {
	sum := sha256.Sum256([]byte(key))
	label := hex.EncodeToString(sum[:8])

	n.mu.Lock()
	defer n.mu.Unlock()
	if _, ok := n.seen[label]; ok {
		return label
	}
	if len(n.seen) >= metricLabelLimit {
		return metricOtherLabel
	}
	n.seen[label] = struct{}{}
	return label
}
