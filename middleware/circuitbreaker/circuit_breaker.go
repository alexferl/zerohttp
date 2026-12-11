package circuitbreaker

import (
	"net/http"
	"slices"
	"sync"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/problem"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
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
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("circuitbreaker.New", cfg); ok {
		c = user.withDefaults()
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

			adm := circ.admit()
			if !adm.allowed {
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
				if completed {
					return
				}
				p := recover()
				if p == http.ErrAbortHandler {
					// A client abort carries no verdict about the backend, so
					// it is not a failure. It still releases the half-open
					// probe slot it was admitted into.
					circ.releaseProbe(adm)
				} else {
					circ.recordResult(r, http.StatusInternalServerError, reg, key, adm)
				}
				if p != nil {
					panic(p)
				}
			}()

			next.ServeHTTP(wrapped, r)
			completed = true
			circ.recordResult(r, wrapped.StatusCode(), reg, key, adm)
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

// evictOldestLocked removes a circuit to make room for a new key. Closed
// circuits are evicted first so client-controlled path keys cannot push a
// tripped circuit out of the table and reset it to closed. If every circuit is
// open or half-open, the oldest one is evicted as a last resort to keep the
// table bounded. The caller must hold cbm.mu.
func (cbm *circuitBreakerMiddleware) evictOldestLocked() {
	fallback := -1
	for i, key := range cbm.order {
		c, ok := cbm.circuits[key]
		if !ok {
			continue
		}
		if fallback < 0 {
			fallback = i
		}
		if c.getState() == StateClosed {
			cbm.order = slices.Delete(cbm.order, i, i+1)
			delete(cbm.circuits, key)
			return
		}
	}
	if fallback >= 0 {
		key := cbm.order[fallback]
		cbm.order = slices.Delete(cbm.order, fallback, fallback+1)
		delete(cbm.circuits, key)
	}
}

// getState returns the current state of the circuit
func (c *circuit) getState() CircuitState {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.state
}

// admit decides whether a request may proceed and records the state that
// admitted it. For half-open state, admission consumes a probe slot.
func (c *circuit) admit() admission {
	c.mu.Lock()
	defer c.mu.Unlock()

	switch c.state {
	case StateClosed:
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
		return admission{
			allowed:    true,
			state:      StateHalfOpen,
			generation: c.stateGeneration,
		}
	}

	return admission{}
}

// releaseProbe releases the half-open slot held by a probe that produced no
// result, such as an aborted request. The slot belongs to the admission
// generation so a late abort cannot release a slot from a later probe period.
func (c *circuit) releaseProbe(adm admission) {
	if adm.state != StateHalfOpen {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.state == StateHalfOpen && c.stateGeneration == adm.generation && c.halfOpenInFlight > 0 {
		c.halfOpenInFlight--
	}
}

// recordResult records the result of a request and updates circuit state.
// Results are attributed to the state that admitted the request, never to the
// current state, so late results cannot trip or close the circuit early.
func (c *circuit) recordResult(r *http.Request, statusCode int, reg metrics.Registry, key string, adm admission) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Ignore results from a state or generation that has already ended.
	if c.state != adm.state || c.stateGeneration != adm.generation {
		return
	}

	isFailure := c.config.IsFailure(r, statusCode)

	switch adm.state {
	case StateClosed:
		if isFailure {
			c.failureCount++
			reg.Counter("circuit_breaker_failures_total", "key").WithLabelValues(key).Inc()
			if c.failureCount >= c.config.FailureThreshold {
				c.state = StateOpen
				c.stateGeneration++
				c.lastFailureTime = time.Now()
				reg.Counter("circuit_breaker_trips_total", "key").WithLabelValues(key).Inc()
			}
		} else {
			c.failureCount = 0
		}
		reg.Counter("circuit_breaker_requests_total", "key", "result").WithLabelValues(key, "allowed").Inc()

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
			reg.Counter("circuit_breaker_failures_total", "key").WithLabelValues(key).Inc()
			reg.Counter("circuit_breaker_trips_total", "key").WithLabelValues(key).Inc()
			reg.Counter("circuit_breaker_requests_total", "key", "result").WithLabelValues(key, "rejected").Inc()
		} else {
			c.successCount++
			if c.successCount >= c.config.SuccessThreshold {
				c.state = StateClosed
				c.stateGeneration++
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
		c.stateGeneration++
		c.failureCount = 0
		c.successCount = 0
		c.halfOpenInFlight = 0
	}
}
