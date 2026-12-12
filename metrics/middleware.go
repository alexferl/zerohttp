package metrics

import (
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
)

// UnmatchedPathLabel is the path label used when a request does not match a
// registered route, including 404 responses. A single label keeps arbitrary
// request paths from creating unbounded metric cardinality.
const UnmatchedPathLabel = "unmatched"

// responseWriter wraps http.ResponseWriter to capture status and size.
// It embeds rwutil.ResponseWriter so optional interfaces (Hijacker, Pusher,
// ReaderFrom, and Unwrap) remain available to handlers and libraries such as
// WebSocket upgraders.
type responseWriter struct {
	*rwutil.ResponseWriter
	statusCode int
	size       int64
}

func (w *responseWriter) WriteHeader(code int) {
	// Informational responses (Early Hints) do not commit the final response,
	// so they must not become the status label.
	if rwutil.IsInformational(code) {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if w.statusCode == 0 {
		w.statusCode = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseWriter) Write(b []byte) (int, error) {
	if w.statusCode == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(b)
	w.size += int64(n)
	return n, err
}

// ReadFrom forwards to the underlying writer while tracking the response size.
func (w *responseWriter) ReadFrom(r io.Reader) (int64, error) {
	if w.statusCode == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.ReadFrom(r)
	w.size += n
	return n, err
}

// Flush implements http.Flusher to support streaming responses like SSE.
func (w *responseWriter) Flush() {
	w.ResponseWriter.Flush()
}

var (
	_ http.ResponseWriter                       = (*responseWriter)(nil)
	_ http.Flusher                              = (*responseWriter)(nil)
	_ http.Hijacker                             = (*responseWriter)(nil)
	_ http.Pusher                               = (*responseWriter)(nil)
	_ io.ReaderFrom                             = (*responseWriter)(nil)
	_ interface{ Unwrap() http.ResponseWriter } = (*responseWriter)(nil)
)

// labelSet holds pre-allocated label slices to avoid allocations per request.
type labelSet struct {
	inFlight  []string
	request   []string
	requestSz []string
}

// Middleware collects HTTP request metrics.
type Middleware struct {
	reg          Registry
	Requests     Counter
	RequestDur   Histogram
	RequestSize  Histogram
	ResponseSize Histogram
	InFlight     Gauge

	DurationBuckets []float64
	SizeBuckets     []float64
	includedPaths   []string
	excludedPaths   []string
	PathLabelFunc   func(string) string
	RoutePattern    func(r *http.Request) (string, bool)
	CustomLabels    func(r *http.Request) map[string]string
	customLabelKeys []string
	initOnce        sync.Once
}

// NewMiddleware creates a new metrics middleware.
// Uses default config if none provided, or merges user config with defaults.
func NewMiddleware(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("metrics.NewMiddleware", cfg); ok {
		c = user.WithDefaults()
	}

	reg := c.Registry
	if reg == nil {
		return func(next http.Handler) http.Handler {
			return next
		}
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "metrics")

	mm := &Middleware{
		reg:             reg,
		DurationBuckets: c.DurationBuckets,
		SizeBuckets:     c.SizeBuckets,
		includedPaths:   c.IncludedPaths,
		excludedPaths:   c.ExcludedPaths,
		PathLabelFunc:   c.PathLabelFunc,
		RoutePattern:    c.RoutePattern,
		CustomLabels:    c.CustomLabels,
	}

	// Only initialize metrics immediately if CustomLabels is not set.
	// If CustomLabels is set, initialize on first request when the label keys
	// are known.
	if c.CustomLabels == nil {
		mm.initOnce.Do(func() {
			mm.initMetrics(reg, nil)
		})
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Add registry to context so other middleware can access it
			r = r.WithContext(WithRegistry(r.Context(), reg))

			// Let the router report the pattern ServeMux matched. The request
			// copies that middleware create with WithContext do not share the
			// Pattern field, so the state is carried by the context instead.
			patternState := &mwutil.RoutePatternState{}
			r = r.WithContext(mwutil.WithRoutePatternState(r.Context(), patternState))

			requestPath := mwutil.OriginalPath(r)
			if !mwutil.ShouldProcessRequest(r, mm.includedPaths, mm.excludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			path := mm.pathLabel(r, requestPath)
			method := r.Method

			var customLabelValues []string
			if mm.CustomLabels != nil {
				customLabels := mm.CustomLabels(r)
				mm.ensureInitialized(reg, customLabels)
				customLabelValues = mm.getCustomLabelValues(customLabels)
			}

			labels := mm.buildLabels(method, path, customLabelValues)

			mm.InFlight.WithLabelValues(labels.inFlight...).Inc()
			defer mm.InFlight.WithLabelValues(labels.inFlight...).Dec()

			// Wrap writer to capture status and size
			wrapped := &responseWriter{
				ResponseWriter: rwutil.NewResponseWriter(w),
				statusCode:     0,
			}

			start := time.Now()

			// Record metrics in defer to ensure they are captured even on panic.
			// We catch the panic here to record the 500 status, then re-panic
			// so the actual Recover middleware (which is outside us in the chain)
			// can handle logging and response.
			defer func() {
				// ServeMux sets r.Pattern while handling the request. Prefer the
				// authoritative pattern for the final labels; the in-flight
				// gauge keeps the label it was incremented with.
				if pattern := mm.requestPathLabel(r, patternState); pattern != "" {
					labels.request[2] = pattern
					labels.requestSz[1] = pattern
				}

				// Check if a panic occurred (inner middleware like Recover didn't catch it,
				// or we're catching it before Recover does)
				if rvr := recover(); rvr != nil {
					// A handler can write a response and then panic. Keep the
					// committed status; only an unwritten response becomes 500.
					if wrapped.statusCode == 0 {
						wrapped.statusCode = http.StatusInternalServerError
					}

					duration := time.Since(start).Seconds()
					labels.request[1] = strconv.Itoa(wrapped.statusCode)

					// Record metrics for the panic request
					mm.Requests.WithLabelValues(labels.request...).Inc()
					mm.RequestDur.WithLabelValues(labels.request...).Observe(duration)

					if r.ContentLength > 0 {
						mm.RequestSize.WithLabelValues(labels.requestSz...).Observe(float64(r.ContentLength))
					}
					if wrapped.size > 0 {
						mm.ResponseSize.WithLabelValues(labels.request...).Observe(float64(wrapped.size))
					}

					// Re-panic so Recover middleware can handle it properly
					panic(rvr)
				}

				// No panic - record normal metrics
				duration := time.Since(start).Seconds()

				status := wrapped.statusCode
				if status == 0 {
					status = http.StatusOK
				}

				labels.request[1] = strconv.Itoa(status)

				mm.Requests.WithLabelValues(labels.request...).Inc()
				mm.RequestDur.WithLabelValues(labels.request...).Observe(duration)

				if r.ContentLength > 0 {
					mm.RequestSize.WithLabelValues(labels.requestSz...).Observe(float64(r.ContentLength))
				}
				if wrapped.size > 0 {
					mm.ResponseSize.WithLabelValues(labels.request...).Observe(float64(wrapped.size))
				}
			}()

			next.ServeHTTP(wrapped, r)
		})
	}
}

// pathLabel resolves the path label before dispatch. ServeMux has not set
// r.Pattern yet, so registered routes are resolved through RoutePattern. HEAD
// requests fall back to their GET route because ServeMux routes implicit HEAD
// to the GET handler. Unmatched requests use UnmatchedPathLabel instead of the
// raw path.
func (mm *Middleware) pathLabel(r *http.Request, requestPath string) string {
	if pattern := patternPathLabel(r.Pattern); pattern != "" {
		return pattern
	}
	if mm.RoutePattern == nil {
		return mm.PathLabelFunc(requestPath)
	}
	if pattern, ok := mm.RoutePattern(r); ok {
		return pattern
	}
	if r.Method == http.MethodHead {
		headReq := *r
		headReq.Method = http.MethodGet
		if pattern, ok := mm.RoutePattern(&headReq); ok {
			return pattern
		}
	}
	return UnmatchedPathLabel
}

// requestPathLabel resolves the final path label after dispatch. Prefer the
// pattern the router matched, then the RoutePattern resolver so a ServeMux
// pattern (including subtree and static patterns) maps to the registered
// route pattern.
func (mm *Middleware) requestPathLabel(r *http.Request, state *mwutil.RoutePatternState) string {
	patternReq := r
	if state != nil {
		if matched := state.Pattern(); matched != "" {
			reqCopy := *r
			reqCopy.Pattern = matched
			patternReq = &reqCopy
		}
	}
	if mm.RoutePattern != nil {
		if pattern, ok := mm.RoutePattern(patternReq); ok {
			return pattern
		}
	}
	return patternPathLabel(patternReq.Pattern)
}

// patternPathLabel converts a ServeMux pattern to a path label. Patterns
// registered with a method are "METHOD /path"; the router's catch-all is the
// bare "/" pattern, which handles unmatched, auto-OPTIONS, and 405 responses.
func patternPathLabel(pattern string) string {
	if pattern == "" {
		return ""
	}
	if _, path, ok := strings.Cut(pattern, " "); ok {
		// The router registers the root route as "METHOD /{$}".
		if path == "/{$}" {
			return "/"
		}
		return path
	}
	if pattern == "/" {
		return UnmatchedPathLabel
	}
	return pattern
}

// buildLabels creates label slices with pre-allocated capacity.
func (mm *Middleware) buildLabels(method, path string, customValues []string) labelSet {
	numCustom := len(customValues)

	// inFlight: method, path + custom
	inFlight := make([]string, 0, 2+numCustom)
	inFlight = append(inFlight, method, path)
	inFlight = append(inFlight, customValues...)

	// request: method, status, path + custom
	// status is placeholder, will be set after request
	request := make([]string, 0, 3+numCustom)
	request = append(request, method, "", path)
	request = append(request, customValues...)

	// requestSz: method, path + custom
	requestSz := make([]string, 0, 2+numCustom)
	requestSz = append(requestSz, method, path)
	requestSz = append(requestSz, customValues...)

	return labelSet{
		inFlight:  inFlight,
		request:   request,
		requestSz: requestSz,
	}
}

// initMetrics initializes metrics with the given custom label keys.
func (mm *Middleware) initMetrics(reg Registry, customLabelKeys []string) {
	mm.customLabelKeys = customLabelKeys

	// Standard labels
	requestLabels := []string{"method", "status", "path"}
	sizeLabels := []string{"method", "path"}
	inFlightLabels := []string{"method", "path"}

	// Add custom labels if provided
	if len(customLabelKeys) > 0 {
		requestLabels = append(requestLabels, customLabelKeys...)
		sizeLabels = append(sizeLabels, customLabelKeys...)
		inFlightLabels = append(inFlightLabels, customLabelKeys...)
	}

	mm.Requests = reg.Counter("http_requests_total", requestLabels...)
	mm.RequestDur = reg.Histogram("http_request_duration_seconds", mm.DurationBuckets, requestLabels...)
	mm.RequestSize = reg.Histogram("http_request_size_bytes", mm.SizeBuckets, sizeLabels...)
	mm.ResponseSize = reg.Histogram("http_response_size_bytes", mm.SizeBuckets, requestLabels...)
	mm.InFlight = reg.Gauge("http_requests_in_flight", inFlightLabels...)
}

// ensureInitialized ensures metrics are initialized with custom label keys.
// sync.Once provides the happens-before edge that makes the metrics fields and
// customLabelKeys visible to every request goroutine.
func (mm *Middleware) ensureInitialized(reg Registry, customLabels map[string]string) {
	mm.initOnce.Do(func() {
		// Extract and sort custom label keys for consistent ordering
		keys := make([]string, 0, len(customLabels))
		for k := range customLabels {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		mm.initMetrics(reg, keys)
	})
}

// getCustomLabelValues returns custom label values in the same order as the keys.
func (mm *Middleware) getCustomLabelValues(customLabels map[string]string) []string {
	values := make([]string, len(mm.customLabelKeys))
	for i, key := range mm.customLabelKeys {
		if v, ok := customLabels[key]; ok {
			values[i] = v
		} else {
			values[i] = ""
		}
	}
	return values
}
