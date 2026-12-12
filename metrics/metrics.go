package metrics

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// Registration errors returned by RegisterCounter, RegisterGauge, and
// RegisterHistogram.
var (
	// ErrDuplicateMetric is returned when a metric name is registered twice.
	ErrDuplicateMetric = errors.New("metrics: metric already registered")
	// ErrMetricTypeConflict is returned when a name is already used by a
	// different metric type, such as a gauge and a counter.
	ErrMetricTypeConflict = errors.New("metrics: metric name already used by another type")
	// ErrLabelMismatch is returned when a name is registered with different
	// label names.
	ErrLabelMismatch = errors.New("metrics: label names do not match")
	// ErrBucketMismatch is returned when a histogram name is registered with
	// different buckets.
	ErrBucketMismatch = errors.New("metrics: histogram buckets do not match")
)

// Registry provides methods for creating and registering metrics.
type Registry interface {
	// Counter creates or returns a counter metric with the given name and
	// labels. The first registration fixes the label names and HELP text.
	// A name used by another metric type, or a different label set, panics.
	Counter(name string, labels ...string) Counter

	// Gauge creates or returns a gauge metric with the given name and labels.
	// The first registration fixes the label names and HELP text.
	// A name used by another metric type, or a different label set, panics.
	Gauge(name string, labels ...string) Gauge

	// Histogram creates or returns a histogram metric with the given name,
	// buckets, and labels. The first registration fixes the labels, buckets,
	// and HELP text. A conflicting registration panics.
	Histogram(name string, buckets []float64, labels ...string) Histogram

	// RegisterCounter creates a counter with HELP text and reports an error
	// instead of panicking on conflicts.
	RegisterCounter(name, help string, labels ...string) (Counter, error)

	// RegisterGauge creates a gauge with HELP text and reports an error
	// instead of panicking on conflicts.
	RegisterGauge(name, help string, labels ...string) (Gauge, error)

	// RegisterHistogram creates a histogram with HELP text and reports an
	// error instead of panicking on conflicts.
	RegisterHistogram(name, help string, buckets []float64, labels ...string) (Histogram, error)

	// RegisterCollector allows custom collectors to add metrics on scrape.
	RegisterCollector(collector Collector)

	// UnregisterCollector removes a collector from the registry.
	UnregisterCollector(collector Collector)

	// Gather returns all metric families for exposition.
	Gather() []MetricFamily
}

// Counter is a monotonically increasing metric.
// Negative, NaN, and infinite increments are ignored. Values are stored with
// fixed-point precision (3 decimal places), so fractional increments are
// preserved to the nearest 0.001.
type Counter interface {
	Inc()
	Add(val float64)
	WithLabelValues(values ...string) Counter
}

// Gauge can go up and down.
// Note: Gauge values are stored with fixed-point precision (3 decimal places).
// Values are rounded to the nearest 0.001. For example, 1.2345 becomes 1.235.
// NaN and infinite values are ignored.
type Gauge interface {
	Inc()
	Dec()
	Set(val float64)
	Add(val float64)
	Sub(val float64)
	WithLabelValues(values ...string) Gauge
}

// Histogram samples observations (e.g., request durations).
// Negative, NaN, and infinite observations are ignored.
type Histogram interface {
	Observe(val float64)
	WithLabelValues(values ...string) Histogram
}

// Collector is for computed metrics (called on each /metrics scrape).
type Collector interface {
	Collect()
}

// MetricFamily represents a group of metrics with the same name.
type MetricFamily struct {
	Name       string
	Help       string
	Type       MetricType
	LabelNames []string
	Metrics    []Metric
}

// MetricType represents the type of a metric.
type MetricType int

const (
	CounterType MetricType = iota
	GaugeType
	HistogramType
)

// Metric represents a single metric with labels and value.
type Metric struct {
	Labels    map[string]string
	Counter   float64
	Gauge     float64
	Histogram *HistogramValue
}

// HistogramValue contains histogram data.
type HistogramValue struct {
	Buckets map[float64]uint64
	Sum     float64
	Count   uint64
}

// String returns the metric type as a string.
func (t MetricType) String() string {
	switch t {
	case CounterType:
		return "counter"
	case GaugeType:
		return "gauge"
	case HistogramType:
		return "histogram"
	default:
		return "unknown"
	}
}

// context key type (private to avoid collisions)
type contextKey struct{}

// WithRegistry adds the registry to the context.
func WithRegistry(ctx context.Context, reg Registry) context.Context {
	return context.WithValue(ctx, contextKey{}, reg)
}

// GetRegistry retrieves the registry from context.
// Returns nil if metrics are not enabled.
func GetRegistry(ctx context.Context) Registry {
	if reg, ok := ctx.Value(contextKey{}).(Registry); ok {
		return reg
	}
	return nil
}

// SafeRegistry returns a registry that safely handles nil.
// If reg is nil, returns a no-op registry that does nothing.
// This allows code to call registry methods without nil checks.
func SafeRegistry(reg Registry) Registry {
	if reg == nil {
		return nopRegistry{}
	}
	return reg
}

// Ensure nopRegistry implements Registry
var _ Registry = (*nopRegistry)(nil)

// nopRegistry is a no-op registry that does nothing.
type nopRegistry struct{}

func (nopRegistry) Counter(string, ...string) Counter                { return nopCounter{} }
func (nopRegistry) Gauge(string, ...string) Gauge                    { return nopGauge{} }
func (nopRegistry) Histogram(string, []float64, ...string) Histogram { return nopHistogram{} }
func (nopRegistry) RegisterCounter(string, string, ...string) (Counter, error) {
	return nopCounter{}, nil
}

func (nopRegistry) RegisterGauge(string, string, ...string) (Gauge, error) {
	return nopGauge{}, nil
}

func (nopRegistry) RegisterHistogram(string, string, []float64, ...string) (Histogram, error) {
	return nopHistogram{}, nil
}

func (nopRegistry) RegisterCollector(Collector)   {}
func (nopRegistry) UnregisterCollector(Collector) {}
func (nopRegistry) Gather() []MetricFamily        { return nil }

// Ensure nopCounter implements Counter
var _ Counter = (*nopCounter)(nil)

// nopCounter is a no-op counter.
type nopCounter struct{}

func (nopCounter) Inc()                              {}
func (nopCounter) Add(float64)                       {}
func (nopCounter) WithLabelValues(...string) Counter { return nopCounter{} }

// Ensure nopGauge implements Gauge
var _ Gauge = (*nopGauge)(nil)

// nopGauge is a no-op gauge.
type nopGauge struct{}

func (nopGauge) Inc()                            {}
func (nopGauge) Dec()                            {}
func (nopGauge) Set(float64)                     {}
func (nopGauge) Add(float64)                     {}
func (nopGauge) Sub(float64)                     {}
func (nopGauge) WithLabelValues(...string) Gauge { return nopGauge{} }

// Ensure nopHistogram implements Histogram
var _ Histogram = (*nopHistogram)(nil)

// nopHistogram is a no-op histogram.
type nopHistogram struct{}

func (nopHistogram) Observe(float64)                     {}
func (nopHistogram) WithLabelValues(...string) Histogram { return nopHistogram{} }

// NewRegistry creates a new metrics registry.
// Default max cardinality is 1000 unique label combinations per metric.
// Pass RegistryConfig{MaxCardinality: N} to customize.
func NewRegistry(cfg ...RegistryConfig) Registry {
	c := DefaultRegistryConfig()
	if user, ok := zconfig.SingleConfig("metrics.NewRegistry", cfg); ok {
		c = user.withDefaults()
	}
	return &registry{
		counters:       make(map[string]*counterVec),
		gauges:         make(map[string]*gaugeVec),
		histograms:     make(map[string]*histogramVec),
		types:          make(map[string]MetricType),
		collectors:     make([]Collector, 0),
		maxCardinality: zconfig.OrDefault(c.MaxCardinality, DefaultMaxCardinality),
	}
}

// RegistryConfig holds optional configuration for the registry.
type RegistryConfig struct {
	// MaxCardinality limits the number of unique label combinations per
	// metric. When the limit is reached, new label combinations are dropped
	// and their handles are no-ops. Existing series are never evicted, so
	// handles already returned by WithLabelValues stay valid.
	// Set to 0 for unlimited (not recommended with user-controlled labels).
	// Use a pointer to distinguish between "not set" and an explicit 0.
	// Default: 1000
	MaxCardinality *int
}

// DefaultMaxCardinality is the default maximum number of unique label
// combinations per metric.
const DefaultMaxCardinality = 1000

// DefaultRegistryConfig returns the default registry configuration.
func DefaultRegistryConfig() RegistryConfig {
	return RegistryConfig{
		MaxCardinality: new(DefaultMaxCardinality),
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c RegistryConfig) withDefaults() RegistryConfig {
	d := DefaultRegistryConfig()
	if c.MaxCardinality != nil {
		d.MaxCardinality = zconfig.ClonePtr(c.MaxCardinality)
	}
	return d
}

// Ensure registry implements Registry
var _ Registry = (*registry)(nil)

// registry is the internal implementation of Registry.
type registry struct {
	mu             sync.RWMutex
	counters       map[string]*counterVec
	gauges         map[string]*gaugeVec
	histograms     map[string]*histogramVec
	types          map[string]MetricType // name -> type, for conflict detection
	collectors     []Collector
	maxCardinality int // 0 = unlimited, default 1000
}

// Ensure counterVec implements Counter
var _ Counter = (*counterVec)(nil)

// counterVec holds counters with different label values.
type counterVec struct {
	name           string
	help           string
	labels         []string
	mu             sync.RWMutex
	values         map[string]*counter
	maxCardinality int // 0 = unlimited
}

// Ensure counter implements Counter
var _ Counter = (*counter)(nil)

// counter is a single counter instance.
type counter struct {
	value atomic.Int64 // stored as fixed-point (val * 1000)
}

func (c *counter) Inc() {
	c.value.Add(1000)
}

func (c *counter) Add(val float64) {
	scaled, ok := scaleValue(val)
	if !ok || scaled <= 0 {
		return
	}
	c.value.Add(scaled)
}

func (c *counter) WithLabelValues(values ...string) Counter {
	return c
}

func (c *counter) Value() float64 {
	return float64(c.value.Load()) / 1000
}

func (cv *counterVec) Inc() {
	cv.WithLabelValues().Inc()
}

func (cv *counterVec) Add(val float64) {
	cv.WithLabelValues().Add(val)
}

func (cv *counterVec) WithLabelValues(values ...string) Counter {
	key := makeLabelKey(values)

	cv.mu.RLock()
	if c, exists := cv.values[key]; exists {
		cv.mu.RUnlock()
		return c
	}
	cv.mu.RUnlock()

	cv.mu.Lock()
	defer cv.mu.Unlock()

	if c, exists := cv.values[key]; exists {
		return c
	}

	// Check cardinality limit. New label combinations beyond the limit are
	// dropped, and any handle created for one is a no-op. Existing series are
	// never evicted, so handles returned earlier stay valid.
	if cv.maxCardinality > 0 && len(cv.values) >= cv.maxCardinality {
		return nopCounter{}
	}

	c := &counter{}
	cv.values[key] = c
	return c
}

// Ensure gaugeVec implements Gauge
var _ Gauge = (*gaugeVec)(nil)

// gaugeVec holds gauges with different label values.
type gaugeVec struct {
	name           string
	help           string
	labels         []string
	mu             sync.RWMutex
	values         map[string]*gauge
	maxCardinality int // 0 = unlimited
}

// Ensure gauge implements Gauge
var _ Gauge = (*gauge)(nil)

// gauge is a single gauge instance.
// Values are stored with fixed-point precision (3 decimal places) using int64.
// The value is multiplied by 1000 for storage, allowing precision to 0.001.
type gauge struct {
	value atomic.Int64 // stored as fixed-point (val * 1000) for atomic operations
}

func (g *gauge) Inc() {
	g.Add(1)
}

func (g *gauge) Dec() {
	g.Add(-1)
}

func (g *gauge) Set(val float64) {
	if scaled, ok := scaleValue(val); ok {
		g.value.Store(scaled)
	}
}

func (g *gauge) Add(val float64) {
	if scaled, ok := scaleValue(val); ok {
		g.value.Add(scaled)
	}
}

func (g *gauge) Sub(val float64) {
	if scaled, ok := scaleValue(val); ok {
		g.value.Add(-scaled)
	}
}

func (g *gauge) WithLabelValues(values ...string) Gauge {
	return g
}

func (g *gauge) Value() float64 {
	return float64(g.value.Load()) / 1000
}

func (gv *gaugeVec) Inc() {
	gv.WithLabelValues().Inc()
}

func (gv *gaugeVec) Dec() {
	gv.WithLabelValues().Dec()
}

func (gv *gaugeVec) Set(val float64) {
	gv.WithLabelValues().Set(val)
}

func (gv *gaugeVec) Add(val float64) {
	gv.WithLabelValues().Add(val)
}

func (gv *gaugeVec) Sub(val float64) {
	gv.WithLabelValues().Sub(val)
}

func (gv *gaugeVec) WithLabelValues(values ...string) Gauge {
	key := makeLabelKey(values)

	gv.mu.RLock()
	if g, exists := gv.values[key]; exists {
		gv.mu.RUnlock()
		return g
	}
	gv.mu.RUnlock()

	gv.mu.Lock()
	defer gv.mu.Unlock()

	if g, exists := gv.values[key]; exists {
		return g
	}

	// Check cardinality limit. New label combinations beyond the limit are
	// dropped, and any handle created for one is a no-op. Existing series are
	// never evicted, so handles returned earlier stay valid.
	if gv.maxCardinality > 0 && len(gv.values) >= gv.maxCardinality {
		return nopGauge{}
	}

	g := &gauge{}
	gv.values[key] = g
	return g
}

// Ensure histogramVec implements Histogram
var _ Histogram = (*histogramVec)(nil)

// histogramVec holds histograms with different label values.
type histogramVec struct {
	name           string
	help           string
	labels         []string
	buckets        []float64
	mu             sync.RWMutex
	values         map[string]*histogram
	maxCardinality int // 0 = unlimited
}

// Ensure histogram implements Histogram
var _ Histogram = (*histogram)(nil)

// histogram is a single histogram instance.
type histogram struct {
	buckets []float64
	counts  []uint64
	sum     atomic.Int64 // stored as fixed-point (val * 1000)
	count   atomic.Uint64
}

// Observe records a value in the histogram.
// Negative, NaN, and infinite values are ignored. Values are stored with
// fixed-point precision (3 decimal places), which is sufficient for typical
// latency measurements (milliseconds).
func (h *histogram) Observe(val float64) {
	if val < 0 {
		return
	}
	scaled, ok := scaleValue(val)
	if !ok {
		return
	}

	h.count.Add(1)
	h.sum.Add(scaled)

	for i, bucket := range h.buckets {
		if val <= bucket {
			atomic.AddUint64(&h.counts[i], 1)
		}
	}
}

func (h *histogram) WithLabelValues(values ...string) Histogram {
	return h
}

func (hv *histogramVec) Observe(val float64) {
	hv.WithLabelValues().Observe(val)
}

func (hv *histogramVec) WithLabelValues(values ...string) Histogram {
	key := makeLabelKey(values)

	hv.mu.RLock()
	if h, exists := hv.values[key]; exists {
		hv.mu.RUnlock()
		return h
	}
	hv.mu.RUnlock()

	hv.mu.Lock()
	defer hv.mu.Unlock()

	if h, exists := hv.values[key]; exists {
		return h
	}

	// Check cardinality limit. New label combinations beyond the limit are
	// dropped, and any handle created for one is a no-op. Existing series are
	// never evicted, so handles returned earlier stay valid.
	if hv.maxCardinality > 0 && len(hv.values) >= hv.maxCardinality {
		return nopHistogram{}
	}

	h := &histogram{
		buckets: hv.buckets,
		counts:  make([]uint64, len(hv.buckets)),
	}
	hv.values[key] = h
	return h
}

func (r *registry) Counter(name string, labels ...string) Counter {
	c, err := r.registerCounter(name, "", false, labels)
	if err != nil {
		panic(err)
	}
	return c
}

func (r *registry) RegisterCounter(name, help string, labels ...string) (Counter, error) {
	return r.registerCounter(name, help, true, labels)
}

func (r *registry) registerCounter(name, help string, strict bool, labels []string) (Counter, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if typ, exists := r.types[name]; exists {
		if typ != CounterType {
			return nopCounter{}, fmt.Errorf("%w: %q is a %s", ErrMetricTypeConflict, name, typ)
		}
		vec := r.counters[name]
		if !slices.Equal(vec.labels, labels) {
			return nopCounter{}, fmt.Errorf("%w: %q has labels %v, got %v", ErrLabelMismatch, name, vec.labels, labels)
		}
		if strict {
			return nopCounter{}, fmt.Errorf("%w: %q", ErrDuplicateMetric, name)
		}
		return vec, nil
	}

	vec := &counterVec{
		name:           name,
		help:           helpOr(help, "Total ", name),
		labels:         slices.Clone(labels),
		values:         make(map[string]*counter),
		maxCardinality: r.maxCardinality,
	}
	r.counters[name] = vec
	r.types[name] = CounterType
	return vec, nil
}

func (r *registry) Gauge(name string, labels ...string) Gauge {
	g, err := r.registerGauge(name, "", false, labels)
	if err != nil {
		panic(err)
	}
	return g
}

func (r *registry) RegisterGauge(name, help string, labels ...string) (Gauge, error) {
	return r.registerGauge(name, help, true, labels)
}

func (r *registry) registerGauge(name, help string, strict bool, labels []string) (Gauge, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if typ, exists := r.types[name]; exists {
		if typ != GaugeType {
			return nopGauge{}, fmt.Errorf("%w: %q is a %s", ErrMetricTypeConflict, name, typ)
		}
		vec := r.gauges[name]
		if !slices.Equal(vec.labels, labels) {
			return nopGauge{}, fmt.Errorf("%w: %q has labels %v, got %v", ErrLabelMismatch, name, vec.labels, labels)
		}
		if strict {
			return nopGauge{}, fmt.Errorf("%w: %q", ErrDuplicateMetric, name)
		}
		return vec, nil
	}

	vec := &gaugeVec{
		name:           name,
		help:           helpOr(help, "Current ", name),
		labels:         slices.Clone(labels),
		values:         make(map[string]*gauge),
		maxCardinality: r.maxCardinality,
	}
	r.gauges[name] = vec
	r.types[name] = GaugeType
	return vec, nil
}

func (r *registry) Histogram(name string, buckets []float64, labels ...string) Histogram {
	h, err := r.registerHistogram(name, "", buckets, false, labels)
	if err != nil {
		panic(err)
	}
	return h
}

func (r *registry) RegisterHistogram(name, help string, buckets []float64, labels ...string) (Histogram, error) {
	return r.registerHistogram(name, help, buckets, true, labels)
}

func (r *registry) registerHistogram(name, help string, buckets []float64, strict bool, labels []string) (Histogram, error) {
	buckets = normalizeBuckets(buckets)

	r.mu.Lock()
	defer r.mu.Unlock()

	if typ, exists := r.types[name]; exists {
		if typ != HistogramType {
			return nopHistogram{}, fmt.Errorf("%w: %q is a %s", ErrMetricTypeConflict, name, typ)
		}
		vec := r.histograms[name]
		if !slices.Equal(vec.labels, labels) {
			return nopHistogram{}, fmt.Errorf("%w: %q has labels %v, got %v", ErrLabelMismatch, name, vec.labels, labels)
		}
		if !slices.Equal(vec.buckets, buckets) {
			return nopHistogram{}, fmt.Errorf("%w: %q has buckets %v, got %v", ErrBucketMismatch, name, vec.buckets, buckets)
		}
		if strict {
			return nopHistogram{}, fmt.Errorf("%w: %q", ErrDuplicateMetric, name)
		}
		return vec, nil
	}

	vec := &histogramVec{
		name:           name,
		help:           helpOr(help, "Distribution of ", name),
		labels:         slices.Clone(labels),
		buckets:        buckets,
		values:         make(map[string]*histogram),
		maxCardinality: r.maxCardinality,
	}
	r.histograms[name] = vec
	r.types[name] = HistogramType
	return vec, nil
}

// helpOr returns help, or a generated default description for name.
func helpOr(help, prefix, name string) string {
	if help != "" {
		return help
	}
	return prefix + name
}

// normalizeBuckets returns the default buckets when buckets is nil and a copy
// of buckets otherwise, so callers cannot mutate the registered schema.
func normalizeBuckets(buckets []float64) []float64 {
	if buckets == nil {
		return []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}
	}
	return slices.Clone(buckets)
}

func (r *registry) RegisterCollector(collector Collector) {
	if isNilCollector(collector) {
		panic("metrics: collector must not be nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.collectors = append(r.collectors, collector)
}

func (r *registry) UnregisterCollector(collector Collector) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for i, c := range r.collectors {
		if sameCollector(c, collector) {
			r.collectors = append(r.collectors[:i], r.collectors[i+1:]...)
			return
		}
	}
}

// isNilCollector reports whether collector is nil, including a typed nil
// pointer stored in the interface.
func isNilCollector(collector Collector) bool {
	if collector == nil {
		return true
	}
	v := reflect.ValueOf(collector)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

// sameCollector compares collectors without panicking on dynamic types that
// are not comparable.
func sameCollector(a, b Collector) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	ta, tb := reflect.TypeOf(a), reflect.TypeOf(b)
	if ta != tb {
		return false
	}
	if ta.Comparable() {
		return a == b
	}
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	if va.Kind() == reflect.Pointer && vb.Kind() == reflect.Pointer {
		return va.Pointer() == vb.Pointer()
	}
	return false
}

func (r *registry) Gather() []MetricFamily {
	// Run collectors first
	r.mu.RLock()
	collectors := make([]Collector, len(r.collectors))
	copy(collectors, r.collectors)
	r.mu.RUnlock()

	for _, c := range collectors {
		c.Collect()
	}

	var families []MetricFamily

	// Gather counters
	r.mu.RLock()
	defer r.mu.RUnlock()

	for name, vec := range r.counters {
		vec.mu.RLock()
		metrics := make([]Metric, 0, len(vec.values))
		for labelKey, c := range vec.values {
			labels := parseLabelKey(labelKey, vec.labels)
			metrics = append(metrics, Metric{
				Labels:  labels,
				Counter: c.Value(),
			})
		}
		vec.mu.RUnlock()

		families = append(families, MetricFamily{
			Name:       name,
			Help:       vec.help,
			Type:       CounterType,
			LabelNames: slices.Clone(vec.labels),
			Metrics:    metrics,
		})
	}

	// Gather gauges
	for name, vec := range r.gauges {
		vec.mu.RLock()
		metrics := make([]Metric, 0, len(vec.values))
		for labelKey, g := range vec.values {
			labels := parseLabelKey(labelKey, vec.labels)
			metrics = append(metrics, Metric{
				Labels: labels,
				Gauge:  g.Value(),
			})
		}
		vec.mu.RUnlock()

		families = append(families, MetricFamily{
			Name:       name,
			Help:       vec.help,
			Type:       GaugeType,
			LabelNames: slices.Clone(vec.labels),
			Metrics:    metrics,
		})
	}

	// Gather histograms
	for name, vec := range r.histograms {
		vec.mu.RLock()
		metrics := make([]Metric, 0, len(vec.values))
		for labelKey, h := range vec.values {
			labels := parseLabelKey(labelKey, vec.labels)
			buckets := make(map[float64]uint64)
			for i, b := range vec.buckets {
				buckets[b] = atomic.LoadUint64(&h.counts[i])
			}
			metrics = append(metrics, Metric{
				Labels: labels,
				Histogram: &HistogramValue{
					Buckets: buckets,
					Sum:     float64(h.sum.Load()) / 1000,
					Count:   h.count.Load(),
				},
			})
		}
		vec.mu.RUnlock()

		families = append(families, MetricFamily{
			Name:       name,
			Help:       vec.help,
			Type:       HistogramType,
			LabelNames: slices.Clone(vec.labels),
			Metrics:    metrics,
		})
	}

	// Sort families by name for consistent output
	sort.Slice(families, func(i, j int) bool {
		return families[i].Name < families[j].Name
	})

	return families
}

// makeLabelKey joins label values with a length prefix, so values that
// contain any byte, including NUL, cannot collide with another series key.
func makeLabelKey(values []string) string {
	var b strings.Builder
	for _, value := range values {
		b.WriteString(strconv.Itoa(len(value)))
		b.WriteByte(':')
		b.WriteString(value)
	}
	return b.String()
}

func parseLabelKey(key string, labelNames []string) map[string]string {
	labels := make(map[string]string, len(labelNames))
	rest := key
	for _, name := range labelNames {
		lengthStr, after, ok := strings.Cut(rest, ":")
		if !ok {
			break
		}
		length, err := strconv.Atoi(lengthStr)
		if err != nil || length < 0 || length > len(after) {
			break
		}
		labels[name] = after[:length]
		rest = after[length:]
	}
	return labels
}

// scaleValue converts a float metric value to fixed-point (val * 1000),
// rounding to the nearest 0.001. NaN and infinite values report false.
func scaleValue(val float64) (int64, bool) {
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, false
	}
	scaled := math.Round(val * 1000)
	if scaled > math.MaxInt64 || scaled < math.MinInt64 {
		return 0, false
	}
	return int64(scaled), true
}
