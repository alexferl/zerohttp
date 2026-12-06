package circuitbreaker

import (
	"net/http"
	"sync"
	"time"

	zconfig "github.com/alexferl/zerohttp/internal/config"
	"github.com/alexferl/zerohttp/internal/problem"
	"github.com/alexferl/zerohttp/internal/rwutil"
	"github.com/alexferl/zerohttp/metrics"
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
	lastFailureTime  time.Time
	mu               sync.RWMutex
	config           Config
}

// circuitBreakerMiddleware manages multiple circuit breakers
type circuitBreakerMiddleware struct {
	circuits map[string]*circuit
	config   Config
	maxKeys  int
	order    []string
	mu       sync.RWMutex
}

// New creates a circuit breaker middleware with the provided configuration
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig
	if len(cfg) > 0 {
		zconfig.Merge(&c, cfg[0])
	}

	maxKeys := max(zconfig.OrDefault(c.MaxKeys, DefaultMaxKeys), 0)

	cbm := &circuitBreakerMiddleware{
		circuits: make(map[string]*circuit),
		config:   c,
		maxKeys:  maxKeys,
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			key := c.KeyExtractor(r)
			circ := cbm.getCircuit(key)

			reg.Gauge("circuit_breaker_state", "key").WithLabelValues(key).Set(float64(circ.getState()))

			if circ.isOpen() {
				reg.Counter("circuit_breaker_requests_total", "key", "result").WithLabelValues(key, "rejected").Inc()
				detail := problem.NewDetail(c.OpenStatusCode, c.OpenMessage)
				_ = detail.RenderAuto(w, r) // Best effort - client may have disconnected
				return
			}

			wrapped := rwutil.NewResponseWriter(w)

			// Record a failure if the handler panics. The deferred call runs
			// before the panic reaches the recover middleware, so half-open
			// probes are released instead of blocking future probes forever.
			completed := false
			defer func() {
				if !completed {
					circ.recordResult(r, http.StatusInternalServerError, reg, key)
				}
			}()

			next.ServeHTTP(wrapped, r)
			completed = true
			circ.recordResult(r, wrapped.StatusCode(), reg, key)
		})
	}
}

// getCircuit gets or creates a circuit breaker for the given key
func (cbm *circuitBreakerMiddleware) getCircuit(key string) *circuit {
	cbm.mu.RLock()
	c, exists := cbm.circuits[key]
	cbm.mu.RUnlock()

	if !exists {
		cbm.mu.Lock()
		// Double-check after acquiring write lock
		c, exists = cbm.circuits[key]
		if !exists {
			if cbm.maxKeys > 0 && len(cbm.circuits) >= cbm.maxKeys {
				cbm.evictOldestLocked()
			}
			c = &circuit{
				state:  StateClosed,
				config: cbm.config,
			}
			cbm.circuits[key] = c
			cbm.order = append(cbm.order, key)
		}
		cbm.mu.Unlock()
	}

	return c
}

// evictOldestLocked removes the oldest circuit. The caller must hold cbm.mu.
func (cbm *circuitBreakerMiddleware) evictOldestLocked() {
	for len(cbm.order) > 0 {
		key := cbm.order[0]
		cbm.order = cbm.order[1:]
		if _, ok := cbm.circuits[key]; ok {
			delete(cbm.circuits, key)
			return
		}
	}
}

// getState returns the current state of the circuit
func (c *circuit) getState() CircuitState {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.state
}

// isOpen checks if the circuit is open or should transition to half-open.
// Returns true if the request should be blocked.
// For half-open state, it checks if max concurrent requests limit is reached.
func (c *circuit) isOpen() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	switch c.state {
	case StateClosed:
		return false
	case StateOpen:
		// Check if we should transition to half-open. The transition request
		// itself is a probe, so count it as in flight.
		if time.Since(c.lastFailureTime) >= c.config.RecoveryTimeout {
			c.state = StateHalfOpen
			c.successCount = 0
			c.halfOpenInFlight = 1
			return false
		}
		return true
	case StateHalfOpen:
		// Check if we've reached the max concurrent requests limit
		if c.halfOpenInFlight >= c.config.MaxHalfOpenRequests {
			return true // Treat as open (reject request)
		}
		c.halfOpenInFlight++
		return false
	}

	return false
}

// recordResult records the result of a request and updates circuit state
func (c *circuit) recordResult(r *http.Request, statusCode int, reg metrics.Registry, key string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	isFailure := c.config.IsFailure(r, statusCode)

	switch c.state {
	case StateClosed:
		if isFailure {
			c.failureCount++
			reg.Counter("circuit_breaker_failures_total", "key").WithLabelValues(key).Inc()
			if c.failureCount >= c.config.FailureThreshold {
				c.state = StateOpen
				c.lastFailureTime = time.Now()
				reg.Counter("circuit_breaker_trips_total", "key").WithLabelValues(key).Inc()
			}
		} else {
			c.failureCount = 0
		}
		reg.Counter("circuit_breaker_requests_total", "key", "result").WithLabelValues(key, "allowed").Inc()

	case StateOpen:
		// In open state, requests are blocked

	case StateHalfOpen:
		// Decrement in-flight counter when request completes.
		if c.halfOpenInFlight > 0 {
			c.halfOpenInFlight--
		}

		if isFailure {
			c.state = StateOpen
			c.lastFailureTime = time.Now()
			c.failureCount++
			c.successCount = 0
			c.halfOpenInFlight = 0
			reg.Counter("circuit_breaker_failures_total", "key").WithLabelValues(key).Inc()
			reg.Counter("circuit_breaker_trips_total", "key").WithLabelValues(key).Inc()
			reg.Counter("circuit_breaker_requests_total", "key", "result").WithLabelValues(key, "rejected").Inc()
		} else {
			c.successCount++
			if c.successCount >= c.config.SuccessThreshold {
				c.state = StateClosed
				c.failureCount = 0
				c.successCount = 0
				c.halfOpenInFlight = 0
			}
			reg.Counter("circuit_breaker_requests_total", "key", "result").WithLabelValues(key, "allowed").Inc()
		}
	}
}

// GetState returns the current state of a circuit (for monitoring)
func (cbm *circuitBreakerMiddleware) GetState(key string) CircuitState {
	cbm.mu.RLock()
	c, exists := cbm.circuits[key]
	cbm.mu.RUnlock()

	if !exists {
		return StateClosed
	}

	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.state
}

// Reset manually resets a circuit breaker (for admin operations)
func (cbm *circuitBreakerMiddleware) Reset(key string) {
	cbm.mu.Lock()
	defer cbm.mu.Unlock()

	if c, exists := cbm.circuits[key]; exists {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.state = StateClosed
		c.failureCount = 0
		c.successCount = 0
		c.halfOpenInFlight = 0
	}
}
