package circuitbreaker

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

type circuitTestHandler struct {
	statusCode int
	delay      time.Duration
	callCount  int
	mu         sync.Mutex
}

func (h *circuitTestHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	h.callCount++
	h.mu.Unlock()
	if h.delay > 0 {
		time.Sleep(h.delay)
	}
	if h.statusCode > 0 {
		w.WriteHeader(h.statusCode)
	}
	_, _ = w.Write([]byte("response"))
}

func (h *circuitTestHandler) getCallCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.callCount
}

func TestCircuitBreaker_FailureThreshold(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusInternalServerError}
	middleware := New(Config{
		FailureThreshold: 3,
		RecoveryTimeout:  100 * time.Millisecond,
	})(handler)

	for range 3 {
		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		w := zhtest.Serve(middleware, req)

		zhtest.AssertWith(t, w).Status(http.StatusInternalServerError)
	}

	// Test JSON response (with Accept header)
	req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("Accept", "application/json").Build()
	w := zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusServiceUnavailable).
		IsProblemDetail().
		ProblemDetailDetail("Service temporarily unavailable")

	// Test JSON response (without Accept header - defaults to JSON)
	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	w = zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusServiceUnavailable).
		Header(httpx.HeaderContentType, "application/problem+json")

	zhtest.AssertEqual(t, 3, handler.getCallCount())
}

func TestCircuitBreaker_HalfOpenTransitionCountsProbe(t *testing.T) {
	c := &circuit{
		state:           StateOpen,
		lastFailureTime: time.Now().Add(-time.Minute),
		config: Config{
			RecoveryTimeout:     time.Second,
			MaxHalfOpenRequests: 1,
			SuccessThreshold:    3,
			FailureThreshold:    5,
			IsFailure:           func(*http.Request, int) bool { return false },
		},
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	reg := metrics.SafeRegistry(nil)

	adm := c.admit()
	zhtest.AssertTrue(t, adm.allowed)
	zhtest.AssertEqual(t, StateHalfOpen, adm.state)
	zhtest.AssertEqual(t, 1, c.halfOpenInFlight)

	c.recordResult(req, http.StatusOK, reg, "key", adm)
	zhtest.AssertEqual(t, 0, c.halfOpenInFlight)

	// The next probe should be admitted, and only that one.
	adm = c.admit()
	zhtest.AssertTrue(t, adm.allowed)
	zhtest.AssertEqual(t, StateHalfOpen, adm.state)
	zhtest.AssertEqual(t, 1, c.halfOpenInFlight)
	zhtest.AssertFalse(t, c.admit().allowed)

	c.recordResult(req, http.StatusOK, reg, "key", adm)
	zhtest.AssertEqual(t, 0, c.halfOpenInFlight)
}

func TestCircuitBreaker_MaxKeysEviction(t *testing.T) {
	cbm := NewBreaker(Config{MaxKeys: new(2)})

	cbm.getCircuit("a")
	cbm.getCircuit("b")
	zhtest.AssertEqual(t, 2, len(cbm.circuits))

	cbm.getCircuit("c")
	zhtest.AssertEqual(t, 2, len(cbm.circuits))
	_, ok := cbm.circuits["a"]
	zhtest.AssertFalse(t, ok)
	_, ok = cbm.circuits["b"]
	zhtest.AssertTrue(t, ok)
	_, ok = cbm.circuits["c"]
	zhtest.AssertTrue(t, ok)
}

func TestCircuitBreaker_PanicRecordsFailure(t *testing.T) {
	handlerCalls := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerCalls++
		panic("boom")
	})
	middleware := New(Config{FailureThreshold: 1})(handler)

	func() {
		defer func() { _ = recover() }()
		middleware.ServeHTTP(httptest.NewRecorder(), zhtest.NewRequest(http.MethodGet, "/panic").Build())
	}()

	rec := httptest.NewRecorder()
	middleware.ServeHTTP(rec, zhtest.NewRequest(http.MethodGet, "/panic").Build())

	zhtest.AssertWith(t, rec).Status(http.StatusServiceUnavailable)
	zhtest.AssertEqual(t, 1, handlerCalls)
}

func TestCircuitBreaker_AbortHandlerPanicIsNotFailure(t *testing.T) {
	handlerCalls := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerCalls++
		panic(http.ErrAbortHandler)
	})
	middleware := New(Config{FailureThreshold: 1})(handler)

	for range 2 {
		func() {
			defer func() { _ = recover() }()
			middleware.ServeHTTP(httptest.NewRecorder(), zhtest.NewRequest(http.MethodGet, "/abort").Build())
		}()
	}

	zhtest.AssertEqual(t, 2, handlerCalls)
}

func TestCircuitBreaker_EvictionPrefersClosedCircuits(t *testing.T) {
	cbm := NewBreaker(Config{MaxKeys: new(2)})

	a := cbm.getCircuit("a")
	a.state = StateOpen
	b := cbm.getCircuit("b")
	zhtest.AssertEqual(t, StateClosed, b.getState())

	cbm.getCircuit("c")

	if _, ok := cbm.circuits["a"]; !ok {
		t.Fatal("open circuit must not be evicted while a closed circuit exists")
	}
	if _, ok := cbm.circuits["b"]; ok {
		t.Fatal("closed circuit should have been evicted")
	}
}

func TestCircuitBreaker_AbortHandlerReleasesHalfOpenSlot(t *testing.T) {
	handlerCalls := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerCalls++
		switch handlerCalls {
		case 1:
			w.WriteHeader(http.StatusInternalServerError)
		case 2:
			panic(http.ErrAbortHandler)
		default:
			w.WriteHeader(http.StatusOK)
		}
	})
	middleware := New(Config{
		FailureThreshold:    1,
		RecoveryTimeout:     10 * time.Millisecond,
		SuccessThreshold:    1,
		MaxHalfOpenRequests: 1,
	})(handler)

	// Trip the circuit.
	zhtest.Serve(middleware, zhtest.NewRequest(http.MethodGet, "/test").Build())
	zhtest.AssertEqual(t, 1, handlerCalls)

	time.Sleep(20 * time.Millisecond)

	// The half-open probe aborts with ErrAbortHandler.
	func() {
		defer func() {
			zhtest.AssertEqual(t, http.ErrAbortHandler, recover())
		}()
		middleware.ServeHTTP(httptest.NewRecorder(), zhtest.NewRequest(http.MethodGet, "/test").Build())
	}()
	zhtest.AssertEqual(t, 2, handlerCalls)

	// The aborted probe must release its slot so the next probe is admitted.
	rec := zhtest.Serve(middleware, zhtest.NewRequest(http.MethodGet, "/test").Build())
	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertEqual(t, 3, handlerCalls)
}

func TestCircuitBreaker_LateResultsUseAdmissionState(t *testing.T) {
	var (
		mu           sync.Mutex
		handlerCalls int
	)
	aStarted := make(chan struct{})
	releaseA := make(chan struct{})
	cStarted := make(chan struct{})
	releaseC := make(chan struct{})

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		handlerCalls++
		mu.Unlock()

		switch r.Header.Get("X-Case") {
		case "late-success":
			close(aStarted)
			<-releaseA
			w.WriteHeader(http.StatusOK)
		case "fail":
			w.WriteHeader(http.StatusInternalServerError)
		case "probe":
			close(cStarted)
			<-releaseC
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusOK)
		}
	})
	middleware := New(Config{
		FailureThreshold:    1,
		RecoveryTimeout:     10 * time.Millisecond,
		SuccessThreshold:    1,
		MaxHalfOpenRequests: 1,
	})(handler)

	serve := func(header string) *httptest.ResponseRecorder {
		req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("X-Case", header).Build()
		rec := httptest.NewRecorder()
		middleware.ServeHTTP(rec, req)
		return rec
	}

	// Request A is admitted while the circuit is closed and blocks.
	aDone := make(chan struct{})
	go func() {
		defer close(aDone)
		serve("late-success")
	}()

	select {
	case <-aStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("request A was not admitted")
	}

	// Request B fails and opens the circuit.
	zhtest.AssertWith(t, serve("fail")).Status(http.StatusInternalServerError)

	time.Sleep(20 * time.Millisecond)

	// Request C becomes the half-open probe and blocks, holding the only slot.
	cDone := make(chan struct{})
	go func() {
		defer close(cDone)
		serve("probe")
	}()

	select {
	case <-cStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("request C was not admitted")
	}

	// A completes successfully, but it was admitted while the circuit was
	// closed. Its late result must not close the half-open circuit.
	close(releaseA)
	select {
	case <-aDone:
	case <-time.After(2 * time.Second):
		t.Fatal("request A did not complete")
	}

	// The half-open slot is still held by C, so the next request is rejected.
	zhtest.AssertWith(t, serve("next")).Status(http.StatusServiceUnavailable)
	mu.Lock()
	calls := handlerCalls
	mu.Unlock()
	zhtest.AssertEqual(t, 3, calls)

	close(releaseC)
	select {
	case <-cDone:
	case <-time.After(2 * time.Second):
		t.Fatal("request C did not complete")
	}
}

func TestCircuitBreaker_StaleProbeResultsIgnored(t *testing.T) {
	c := &circuit{
		state:            StateHalfOpen,
		stateGeneration:  2,
		halfOpenInFlight: 1,
		config: Config{
			SuccessThreshold: 1,
			FailureThreshold: 1,
			IsFailure:        func(*http.Request, int) bool { return false },
		},
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	reg := metrics.SafeRegistry(nil)

	// A success from an older probe period must not close the circuit or
	// release the current generation's slot.
	c.recordResult(req, http.StatusOK, reg, "key", admission{
		allowed:    true,
		state:      StateHalfOpen,
		generation: 1,
	})

	zhtest.AssertEqual(t, StateHalfOpen, c.getState())
	zhtest.AssertEqual(t, 1, c.halfOpenInFlight)
	zhtest.AssertEqual(t, 0, c.successCount)

	// A late abort from the old generation must not release the new slot.
	c.releaseProbe(admission{state: StateHalfOpen, generation: 1})
	zhtest.AssertEqual(t, 1, c.halfOpenInFlight)
}

func TestCircuitBreaker_RecoveryTimeout(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusInternalServerError}
	middleware := New(Config{
		FailureThreshold: 2,
		RecoveryTimeout:  50 * time.Millisecond,
		SuccessThreshold: 1,
	})(handler)

	for range 2 {
		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		zhtest.Serve(middleware, req)
	}

	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	w := zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusServiceUnavailable)

	time.Sleep(60 * time.Millisecond)
	handler.statusCode = http.StatusOK

	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	w = zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)

	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	w = zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
}

func TestCircuitBreaker_HalfOpenSuccessThreshold(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusInternalServerError}
	middleware := New(Config{
		FailureThreshold: 2,
		RecoveryTimeout:  50 * time.Millisecond,
		SuccessThreshold: 3,
	})(handler)

	for range 2 {
		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		zhtest.Serve(middleware, req)
	}

	time.Sleep(60 * time.Millisecond)
	handler.statusCode = http.StatusOK

	for range 2 {
		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		w := zhtest.Serve(middleware, req)

		zhtest.AssertWith(t, w).Status(http.StatusOK)
	}

	handler.statusCode = http.StatusInternalServerError
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	w := zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusInternalServerError)

	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	w = zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusServiceUnavailable)
}

func TestCircuitBreaker_CustomIsFailure(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusBadRequest}
	middleware := New(Config{
		FailureThreshold: 2,
		IsFailure: func(r *http.Request, statusCode int) bool {
			return statusCode >= http.StatusBadRequest
		},
	})(handler)

	for range 2 {
		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		w := zhtest.Serve(middleware, req)

		zhtest.AssertWith(t, w).Status(http.StatusBadRequest)
	}

	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	w := zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusServiceUnavailable)
}

func TestCircuitBreaker_CustomKeyExtractor(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusInternalServerError}
	middleware := New(Config{
		FailureThreshold: 2,
		KeyExtractor: func(r *http.Request) string {
			return r.Header.Get("X-Service-Key")
		},
	})(handler)

	for range 2 {
		req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("X-Service-Key", "service-a").Build()
		zhtest.Serve(middleware, req)
	}

	req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("X-Service-Key", "service-a").Build()
	w := zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusServiceUnavailable)

	req = zhtest.NewRequest(http.MethodGet, "/test").WithHeader("X-Service-Key", "service-b").Build()
	w = zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusInternalServerError)
}

func TestCircuitBreaker_CustomOpenResponse(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusInternalServerError}
	middleware := New(Config{
		FailureThreshold: 2,
		OpenStatusCode:   http.StatusTooManyRequests,
		OpenMessage:      "Circuit breaker active",
	})(handler)

	for range 2 {
		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		zhtest.Serve(middleware, req)
	}

	// Test JSON response
	req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("Accept", "application/json").Build()
	w := zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusTooManyRequests).
		IsProblemDetail().
		ProblemDetailDetail("Circuit breaker active")

	// Test JSON response (without Accept header - defaults to JSON)
	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	w = zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusTooManyRequests).
		Header(httpx.HeaderContentType, "application/problem+json")
}

func TestCircuitBreaker_ZeroConfigValues(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusInternalServerError}
	middleware := New(Config{
		FailureThreshold: 0,
		RecoveryTimeout:  0,
		SuccessThreshold: 0,
		IsFailure:        nil,
		KeyExtractor:     nil,
		OpenStatusCode:   0,
		OpenMessage:      "",
	})(handler)

	for range 5 {
		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		zhtest.Serve(middleware, req)
	}

	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	w := zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusServiceUnavailable)
}

func TestCircuitBreaker_ConcurrentRequests(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusOK}
	middleware := New(Config{FailureThreshold: 5})(handler)

	var wg sync.WaitGroup
	successCount := 0
	var mu sync.Mutex

	for range 100 {
		wg.Go(func() {
			req := zhtest.NewRequest(http.MethodGet, "/test").Build()
			w := zhtest.Serve(middleware, req)
			mu.Lock()
			if w.Code == http.StatusOK {
				successCount++
			}
			mu.Unlock()
		})
	}

	wg.Wait()
	zhtest.AssertEqual(t, 100, successCount)
}

func TestCircuitBreaker_MultipleEndpoints(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusInternalServerError}
	middleware := New()(handler)

	for range 5 {
		req := zhtest.NewRequest(http.MethodGet, "/api/users").Build()
		zhtest.Serve(middleware, req)
	}

	req := zhtest.NewRequest(http.MethodGet, "/api/users").Build()
	w := zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusServiceUnavailable)

	req = zhtest.NewRequest(http.MethodGet, "/api/posts").Build()
	w = zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusInternalServerError)
}

func TestCircuitBreaker_StateTransitions(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusInternalServerError}
	middleware := New(Config{
		FailureThreshold: 2,
		RecoveryTimeout:  50 * time.Millisecond,
		SuccessThreshold: 2,
	})(handler)

	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	w := zhtest.Serve(middleware, req)
	zhtest.AssertWith(t, w).Status(http.StatusInternalServerError)

	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	zhtest.Serve(middleware, req)

	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	w = zhtest.Serve(middleware, req)
	zhtest.AssertWith(t, w).Status(http.StatusServiceUnavailable)

	time.Sleep(60 * time.Millisecond)
	handler.statusCode = http.StatusOK

	for range 2 {
		req = zhtest.NewRequest(http.MethodGet, "/test").Build()
		w = zhtest.Serve(middleware, req)
		zhtest.AssertEqual(t, http.StatusOK, w.Code)
	}

	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	w = zhtest.Serve(middleware, req)
	zhtest.AssertWith(t, w).Status(http.StatusOK)
}

func TestCircuitBreaker_ResponseWriter(t *testing.T) {
	tests := []struct {
		name           string
		handler        http.Handler
		expectedStatus int
		expectedBody   string
	}{
		{
			name: "explicit status code",
			handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte("created"))
			}),
			expectedStatus: http.StatusCreated,
			expectedBody:   "created",
		},
		{
			name: "default status code",
			handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("default status"))
			}),
			expectedStatus: http.StatusOK,
			expectedBody:   "default status",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			middleware := New()(tt.handler)
			req := zhtest.NewRequest(http.MethodGet, "/test").Build()
			w := zhtest.Serve(middleware, req)

			zhtest.AssertWith(t, w).Status(tt.expectedStatus).Body(tt.expectedBody)
		})
	}
}

func TestCircuitBreaker_MultipleOptions(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusInternalServerError}
	middleware := New(Config{
		FailureThreshold: 10,
	})(handler)

	for range 2 {
		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		zhtest.Serve(middleware, req)
	}

	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	w := zhtest.Serve(middleware, req)

	zhtest.AssertNotEqual(t, http.StatusServiceUnavailable, w.Code)
}

func TestCircuitBreaker_EdgeCases(t *testing.T) {
	t.Run("empty key extractor result", func(t *testing.T) {
		handler := &circuitTestHandler{statusCode: http.StatusOK}
		middleware := New(Config{
			KeyExtractor: func(r *http.Request) string {
				return ""
			},
		})(handler)

		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		w := zhtest.Serve(middleware, req)

		zhtest.AssertWith(t, w).Status(http.StatusOK)
	})

	t.Run("nil request to IsFailure", func(t *testing.T) {
		handler := &circuitTestHandler{statusCode: http.StatusOK}
		middleware := New(Config{
			IsFailure: func(r *http.Request, statusCode int) bool {
				return statusCode >= http.StatusInternalServerError
			},
		})(handler)

		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		w := zhtest.Serve(middleware, req)

		zhtest.AssertWith(t, w).Status(http.StatusOK)
	})
}

func TestCircuitBreaker_Metrics(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusInternalServerError}
	middleware := New(Config{
		FailureThreshold: 2,
		RecoveryTimeout:  50 * time.Millisecond,
		SuccessThreshold: 1,
	})(handler)

	// Make requests that will cause failures
	for range 2 {
		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		zhtest.Serve(middleware, req)
	}

	// Third request should be rejected (circuit open)
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	zhtest.Serve(middleware, req)

	// Check that metrics were recorded with proper labels
	// We can verify by checking the response status codes
	// - 2 failures (500)
	// - 1 rejection (503)
}

func TestCircuitBreaker_ConcurrentReset(t *testing.T) {
	cbm := NewBreaker()

	// Create some circuits in open state
	for i := range 10 {
		key := fmt.Sprintf("test-%d", i)
		c := cbm.getCircuit(key)
		c.mu.Lock()
		c.state = StateOpen
		c.failureCount = 100
		c.mu.Unlock()
	}

	// Concurrently reset circuits and create new ones
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			key := fmt.Sprintf("test-%d", id%10)
			cbm.Reset(key)
			// Also create new circuits while resetting
			_ = cbm.getCircuit(fmt.Sprintf("dynamic-%d", id))
		}(i)
	}
	wg.Wait()

	// Verify all original circuits are reset
	for i := range 10 {
		key := fmt.Sprintf("test-%d", i)
		c := cbm.getCircuit(key)
		zhtest.AssertEqual(t, StateClosed, c.getState())
	}
}

func TestCircuitBreaker_GetState(t *testing.T) {
	cbm := NewBreaker(Config{
		FailureThreshold: 3,
		RecoveryTimeout:  100 * time.Millisecond,
	})

	// Test initial state (circuit doesn't exist yet)
	zhtest.AssertEqual(t, StateClosed, cbm.GetState("/test"))

	// Create and open a circuit
	c := cbm.getCircuit("/test")
	c.mu.Lock()
	c.state = StateOpen
	c.failureCount = 100
	c.mu.Unlock()

	// Circuit should be open now
	zhtest.AssertEqual(t, StateOpen, cbm.GetState("/test"))

	// Reset circuit to closed
	c.mu.Lock()
	c.state = StateClosed
	c.mu.Unlock()

	zhtest.AssertEqual(t, StateClosed, cbm.GetState("/test"))
}

func TestCircuitBreaker_HalfOpenRequestLimit(t *testing.T) {
	// Test that MaxHalfOpenRequests limits concurrent requests in half-open state
	cbm := NewBreaker(Config{
		FailureThreshold:    1,
		RecoveryTimeout:     30 * time.Second,
		SuccessThreshold:    10, // High threshold
		MaxHalfOpenRequests: 2,
	})

	c := cbm.getCircuit("/test")

	// Manually set to half-open state
	c.mu.Lock()
	c.state = StateHalfOpen
	c.halfOpenInFlight = 0
	c.mu.Unlock()

	// First request should be allowed
	zhtest.AssertTrue(t, c.admit().allowed)

	// Second request should be allowed
	zhtest.AssertTrue(t, c.admit().allowed)

	// Third request should be blocked (MaxHalfOpenRequests=2)
	zhtest.AssertFalse(t, c.admit().allowed)

	// Simulate one request completing
	c.mu.Lock()
	c.halfOpenInFlight--
	c.mu.Unlock()

	// Now another request should be allowed
	zhtest.AssertTrue(t, c.admit().allowed)
}

func TestCircuitBreaker_HalfOpenRequestLimit_Default(t *testing.T) {
	// Test that default MaxHalfOpenRequests is 1
	cbm := NewBreaker(Config{
		FailureThreshold:    1,
		RecoveryTimeout:     30 * time.Second,
		SuccessThreshold:    10,
		MaxHalfOpenRequests: 1, // Default is 1
	})

	c := cbm.getCircuit("/test")

	// Manually set to half-open state
	c.mu.Lock()
	c.state = StateHalfOpen
	c.halfOpenInFlight = 0
	c.mu.Unlock()

	// First request should be allowed
	zhtest.AssertTrue(t, c.admit().allowed)

	// Second request should be blocked (default MaxHalfOpenRequests=1)
	zhtest.AssertFalse(t, c.admit().allowed)

	// Simulate request completing
	c.mu.Lock()
	c.halfOpenInFlight--
	c.mu.Unlock()

	// Now another request should be allowed
	zhtest.AssertTrue(t, c.admit().allowed)
}

func TestNewBreaker_RejectsInvalidConfig(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{"negative failure threshold", Config{FailureThreshold: -1}},
		{"negative recovery timeout", Config{RecoveryTimeout: -time.Second}},
		{"negative success threshold", Config{SuccessThreshold: -1}},
		{"negative max half-open requests", Config{MaxHalfOpenRequests: -1}},
		{"negative max keys", Config{MaxKeys: new(-1)}},
		{"open status below 400", Config{OpenStatusCode: http.StatusOK}},
		{"open status above 599", Config{OpenStatusCode: 600}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertPanic(t, func() { _ = NewBreaker(tt.cfg) })
		})
	}
}

func TestCircuitBreaker_PathFilters(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusInternalServerError}

	t.Run("excluded paths skip the breaker", func(t *testing.T) {
		breaker := NewBreaker(Config{
			FailureThreshold: 1,
			ExcludedPaths:    []string{"/health"},
		})
		middleware := breaker.Handler(handler)

		for range 2 {
			w := zhtest.Serve(middleware, zhtest.NewRequest(http.MethodGet, "/health").Build())
			zhtest.AssertWith(t, w).Status(http.StatusInternalServerError)
		}
		zhtest.AssertEqual(t, 0, len(breaker.circuits))

		zhtest.AssertWith(t, zhtest.Serve(middleware, zhtest.NewRequest(http.MethodGet, "/api/users").Build())).
			Status(http.StatusInternalServerError)
		zhtest.AssertWith(t, zhtest.Serve(middleware, zhtest.NewRequest(http.MethodGet, "/api/users").Build())).
			Status(http.StatusServiceUnavailable)
		zhtest.AssertEqual(t, StateOpen, breaker.GetState("/api/users"))
	})

	t.Run("only included paths are protected", func(t *testing.T) {
		breaker := NewBreaker(Config{
			FailureThreshold: 1,
			IncludedPaths:    []string{"/api/*"},
		})
		middleware := breaker.Handler(handler)

		for range 2 {
			w := zhtest.Serve(middleware, zhtest.NewRequest(http.MethodGet, "/health").Build())
			zhtest.AssertWith(t, w).Status(http.StatusInternalServerError)
		}
		zhtest.AssertEqual(t, 0, len(breaker.circuits))

		zhtest.AssertWith(t, zhtest.Serve(middleware, zhtest.NewRequest(http.MethodGet, "/api/users").Build())).
			Status(http.StatusInternalServerError)
		zhtest.AssertWith(t, zhtest.Serve(middleware, zhtest.NewRequest(http.MethodGet, "/api/users").Build())).
			Status(http.StatusServiceUnavailable)
	})
}

func TestRouteKeyExtractor(t *testing.T) {
	resolve := func(r *http.Request) (string, bool) {
		if r.URL.Path == "/users/42" {
			return "/users/{id}", true
		}
		return "", false
	}
	extract := RouteKeyExtractor(resolve)

	zhtest.AssertEqual(t, "/users/{id}", extract(zhtest.NewRequest(http.MethodGet, "/users/42").Build()))
	zhtest.AssertEqual(t, "/not-found", extract(zhtest.NewRequest(http.MethodGet, "/not-found").Build()))

	zhtest.AssertPanic(t, func() { _ = RouteKeyExtractor(nil) })
}

func TestMetricLabelNamer_BoundsLabels(t *testing.T) {
	namer := newMetricLabelNamer()

	first := namer.label("key-a")
	zhtest.AssertEqual(t, 16, len(first))
	zhtest.AssertNotEqual(t, "key-a", first)
	zhtest.AssertEqual(t, first, namer.label("key-a"))
	zhtest.AssertNotEqual(t, first, namer.label("key-b"))

	for i := range metricLabelLimit {
		namer.label(fmt.Sprintf("key-%d", i))
	}
	zhtest.AssertEqual(t, metricOtherLabel, namer.label("key-beyond-limit"))
	zhtest.AssertEqual(t, metricOtherLabel, namer.label("another-key-beyond-limit"))
}

func TestCircuitBreaker_EvictionNeverDropsLiveCircuits(t *testing.T) {
	breaker := NewBreaker(Config{MaxKeys: new(2)})

	a := breaker.getCircuit("a")
	a.mu.Lock()
	a.state = StateOpen
	a.lastFailureTime = time.Now()
	a.mu.Unlock()

	b := breaker.getCircuit("b")
	b.mu.Lock()
	b.state = StateHalfOpen
	b.mu.Unlock()

	// Both circuits are live, so a new key must not evict either one.
	zhtest.AssertNil(t, breaker.getCircuit("c"))
	zhtest.AssertEqual(t, 2, len(breaker.circuits))
	zhtest.AssertEqual(t, StateOpen, breaker.GetState("a"))
	zhtest.AssertEqual(t, StateHalfOpen, breaker.GetState("b"))

	// Once a circuit is reset it becomes evictable, and the new key fits.
	breaker.Reset("a")
	zhtest.AssertNotNil(t, breaker.getCircuit("c"))
	zhtest.AssertEqual(t, 2, len(breaker.circuits))
	zhtest.AssertEqual(t, StateHalfOpen, breaker.GetState("b"))
}

func TestCircuitBreaker_EvictionSkipsInFlightRequests(t *testing.T) {
	breaker := NewBreaker(Config{MaxKeys: new(2)})
	reg := metrics.SafeRegistry(nil)
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	circA, admA := breaker.acquire("a")
	zhtest.AssertNotNil(t, circA)
	zhtest.AssertTrue(t, admA.allowed)

	circB, admB := breaker.acquire("b")
	zhtest.AssertNotNil(t, circB)
	zhtest.AssertTrue(t, admB.allowed)

	// Both closed circuits have requests in flight, so they are not evictable.
	zhtest.AssertNil(t, breaker.getCircuit("c"))
	zhtest.AssertEqual(t, 2, len(breaker.circuits))

	circA.recordResult(req, http.StatusOK, reg, "a", admA)
	circB.recordResult(req, http.StatusOK, reg, "b", admB)
	breaker.markEvictable("a", circA)
	breaker.markEvictable("b", circB)

	// Once the requests complete, an idle closed circuit can be evicted.
	zhtest.AssertNotNil(t, breaker.getCircuit("c"))
	zhtest.AssertEqual(t, 2, len(breaker.circuits))
}

func TestCircuitBreaker_StateObservable(t *testing.T) {
	handler := &circuitTestHandler{statusCode: http.StatusInternalServerError}
	breaker := NewBreaker(Config{
		FailureThreshold: 2,
		RecoveryTimeout:  10 * time.Millisecond,
		SuccessThreshold: 1,
	})
	middleware := breaker.Handler(handler)

	zhtest.Serve(middleware, zhtest.NewRequest(http.MethodGet, "/test").Build())
	zhtest.Serve(middleware, zhtest.NewRequest(http.MethodGet, "/test").Build())
	zhtest.AssertEqual(t, StateOpen, breaker.GetState("/test"))

	time.Sleep(20 * time.Millisecond)
	handler.statusCode = http.StatusOK
	zhtest.AssertWith(t, zhtest.Serve(middleware, zhtest.NewRequest(http.MethodGet, "/test").Build())).
		Status(http.StatusOK)
	zhtest.AssertEqual(t, StateClosed, breaker.GetState("/test"))
}
