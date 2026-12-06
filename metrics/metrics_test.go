package metrics

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/alexferl/zerohttp/zhtest"
)

func TestNewRegistry(t *testing.T) {
	reg := NewRegistry()
	zhtest.AssertNotNil(t, reg)
}

func TestCounter(t *testing.T) {
	reg := NewRegistry().(*registry)

	// Create counter
	c := reg.Counter("test_counter", "label")

	// Increment with different label values
	c.WithLabelValues("value1").Inc()
	c.WithLabelValues("value1").Inc()
	c.WithLabelValues("value2").Inc()

	// Gather and check
	families := reg.Gather()
	var found bool
	for _, f := range families {
		if f.Name == "test_counter" {
			found = true
			zhtest.AssertEqual(t, 2, len(f.Metrics))
		}
	}
	zhtest.AssertTrue(t, found)
}

func TestCounterAdd(t *testing.T) {
	reg := NewRegistry()
	c := reg.Counter("test_counter_add", "label")

	c.WithLabelValues("a").Add(5)
	c.WithLabelValues("a").Add(3)
	c.WithLabelValues("b").Add(10)

	families := reg.Gather()
	for _, f := range families {
		if f.Name == "test_counter_add" {
			for _, m := range f.Metrics {
				if m.Labels["label"] == "a" {
					zhtest.AssertEqual(t, uint64(8), m.Counter)
				}
				if m.Labels["label"] == "b" {
					zhtest.AssertEqual(t, uint64(10), m.Counter)
				}
			}
		}
	}
}

func TestGauge(t *testing.T) {
	reg := NewRegistry()

	// Create gauge
	g := reg.Gauge("test_gauge", "label")

	// Set and modify
	g.WithLabelValues("a").Set(10)
	g.WithLabelValues("a").Inc()
	g.WithLabelValues("a").Add(5)
	g.WithLabelValues("a").Sub(2)
	g.WithLabelValues("b").Set(20)
	g.WithLabelValues("b").Dec()

	// Gather and check
	families := reg.Gather()
	var found bool
	for _, f := range families {
		if f.Name == "test_gauge" {
			found = true
			zhtest.AssertEqual(t, GaugeType, f.Type)
			// Check values: a = 10 + 1 + 5 - 2 = 14, b = 20 - 1 = 19
			for _, m := range f.Metrics {
				if m.Labels["label"] == "a" {
					zhtest.AssertEqual(t, float64(14), m.Gauge)
				}
				if m.Labels["label"] == "b" {
					zhtest.AssertEqual(t, float64(19), m.Gauge)
				}
			}
		}
	}
	zhtest.AssertTrue(t, found)
}

func TestHistogram(t *testing.T) {
	reg := NewRegistry()

	// Create histogram with custom buckets
	buckets := []float64{0.1, 0.5, 1.0, 5.0}
	h := reg.Histogram("test_histogram", buckets, "method")

	// Observe values
	h.WithLabelValues("GET").Observe(0.05)
	h.WithLabelValues("GET").Observe(0.3)
	h.WithLabelValues("GET").Observe(2.0)
	h.WithLabelValues("POST").Observe(0.7)

	// Gather and check
	families := reg.Gather()
	var found bool
	for _, f := range families {
		if f.Name == "test_histogram" {
			found = true
			zhtest.AssertEqual(t, HistogramType, f.Type)
			zhtest.AssertEqual(t, 2, len(f.Metrics))
		}
	}
	zhtest.AssertTrue(t, found)
}

func TestContext(t *testing.T) {
	reg := NewRegistry()

	// Test adding to context
	ctx := context.Background()
	ctx = WithRegistry(ctx, reg)

	// Test retrieving from context
	retrieved := GetRegistry(ctx)
	zhtest.AssertEqual(t, reg, retrieved)

	// Test nil context
	emptyCtx := context.Background()
	zhtest.AssertNil(t, GetRegistry(emptyCtx))
}

func TestCollector(t *testing.T) {
	reg := NewRegistry().(*registry)

	// Create a custom collector
	collector := &testCollector{
		gauge: reg.Gauge("custom_metric", "label"),
		value: 42,
	}

	reg.RegisterCollector(collector)

	// Gather should call Collect
	reg.Gather()

	// Check that the collector was called
	zhtest.AssertTrue(t, collector.collected)
}

type testCollector struct {
	gauge     Gauge
	value     float64
	collected bool
}

func (c *testCollector) Collect() {
	c.collected = true
	c.gauge.WithLabelValues("test").Set(c.value)
}

func TestGatherSorting(t *testing.T) {
	reg := NewRegistry()

	// Create metrics in non-alphabetical order
	reg.Counter("zebra", "x")
	reg.Counter("alpha", "y")
	reg.Gauge("middle", "z")

	families := reg.Gather()

	// Check families are sorted by name
	zhtest.AssertEqual(t, 3, len(families))
	zhtest.AssertEqual(t, "alpha", families[0].Name)
	zhtest.AssertEqual(t, "middle", families[1].Name)
	zhtest.AssertEqual(t, "zebra", families[2].Name)
}

func TestCounterVecMethods(t *testing.T) {
	reg := NewRegistry().(*registry)

	// Test counterVec methods that delegate to default counter
	cv := reg.Counter("counter_vec_test").(*counterVec)

	// Inc without labels
	cv.Inc()

	// Add without labels
	cv.Add(5)

	families := reg.Gather()
	var found bool
	for _, f := range families {
		if f.Name == "counter_vec_test" {
			found = true
			zhtest.AssertEqual(t, 1, len(f.Metrics))
			zhtest.AssertEqual(t, uint64(6), f.Metrics[0].Counter)
		}
	}
	zhtest.AssertTrue(t, found)
}

func TestGaugeVecMethods(t *testing.T) {
	reg := NewRegistry().(*registry)

	// Test gaugeVec methods that delegate to default gauge
	gv := reg.Gauge("gauge_vec_test").(*gaugeVec)

	// Inc without labels
	gv.Inc()

	// Dec without labels
	gv.Dec()

	// Set without labels
	gv.Set(42)

	// Add without labels
	gv.Add(8)

	families := reg.Gather()
	var found bool
	for _, f := range families {
		if f.Name == "gauge_vec_test" {
			found = true
			zhtest.AssertEqual(t, 1, len(f.Metrics))
			zhtest.AssertEqual(t, float64(50), f.Metrics[0].Gauge)
		}
	}
	zhtest.AssertTrue(t, found)
}

func TestHistogramVecMethods(t *testing.T) {
	reg := NewRegistry()

	// Test histogramVec methods that delegate to default histogram
	hv := reg.Histogram("histogram_vec_test", []float64{0.1, 0.5, 1.0}).(*histogramVec)

	// Observe without labels
	hv.Observe(0.3)
	hv.Observe(0.8)

	families := reg.Gather()
	var found bool
	for _, f := range families {
		if f.Name == "histogram_vec_test" {
			found = true
			zhtest.AssertEqual(t, 1, len(f.Metrics))
			zhtest.AssertEqual(t, uint64(2), f.Metrics[0].Histogram.Count)
		}
	}
	zhtest.AssertTrue(t, found)
}

func TestCounterWithLabelValuesNoLabels(t *testing.T) {
	reg := NewRegistry()

	// Create counter with no labels
	c := reg.Counter("no_label_counter")

	// WithLabelValues with no args should return the same counter
	c1 := c.WithLabelValues()
	c1.Inc()

	c2 := c.WithLabelValues()
	c2.Inc()

	families := reg.Gather()
	for _, f := range families {
		if f.Name == "no_label_counter" {
			zhtest.AssertEqual(t, 1, len(f.Metrics))
			zhtest.AssertEqual(t, uint64(2), f.Metrics[0].Counter)
		}
	}
}

func TestGaugeWithLabelValuesNoLabels(t *testing.T) {
	reg := NewRegistry()

	// Create gauge with no labels
	g := reg.Gauge("no_label_gauge")

	// WithLabelValues with no args should return the same gauge
	g1 := g.WithLabelValues()
	g1.Set(10)

	g2 := g.WithLabelValues()
	g2.Add(5)

	families := reg.Gather()
	for _, f := range families {
		if f.Name == "no_label_gauge" {
			zhtest.AssertEqual(t, 1, len(f.Metrics))
			zhtest.AssertEqual(t, float64(15), f.Metrics[0].Gauge)
		}
	}
}

func TestHistogramWithLabelValuesNoLabels(t *testing.T) {
	reg := NewRegistry()

	// Create histogram with no labels
	h := reg.Histogram("no_label_histogram", []float64{0.1, 0.5})

	// WithLabelValues with no args should return the same histogram
	h1 := h.WithLabelValues()
	h1.Observe(0.05)

	h2 := h.WithLabelValues()
	h2.Observe(0.3)

	families := reg.Gather()
	for _, f := range families {
		if f.Name == "no_label_histogram" {
			zhtest.AssertEqual(t, 1, len(f.Metrics))
			zhtest.AssertEqual(t, uint64(2), f.Metrics[0].Histogram.Count)
		}
	}
}

func TestUnregisterCollector(t *testing.T) {
	reg := NewRegistry().(*registry)

	collector1 := &testCollector{
		gauge: reg.Gauge("unregister_test1"),
		value: 1,
	}
	collector2 := &testCollector{
		gauge: reg.Gauge("unregister_test2"),
		value: 2,
	}

	reg.RegisterCollector(collector1)
	reg.RegisterCollector(collector2)

	// Unregister first collector
	reg.UnregisterCollector(collector1)

	// Gather should only call collector2
	reg.Gather()

	zhtest.AssertFalse(t, collector1.collected)
	zhtest.AssertTrue(t, collector2.collected)
}

func TestUnregisterCollector_NotFound(t *testing.T) {
	reg := NewRegistry().(*registry)

	collector := &testCollector{
		gauge: reg.Gauge("not_found_test"),
		value: 1,
	}

	// Unregister a collector that was never registered - should not panic
	reg.UnregisterCollector(collector)
}

func TestCounterVec_Concurrent(t *testing.T) {
	reg := NewRegistry()
	c := reg.Counter("concurrent_counter", "label")

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.WithLabelValues("same").Inc()
		}()
	}
	wg.Wait()

	families := reg.Gather()
	var found bool
	for _, f := range families {
		if f.Name == "concurrent_counter" {
			found = true
			zhtest.AssertEqual(t, 1, len(f.Metrics))
			zhtest.AssertEqual(t, uint64(100), f.Metrics[0].Counter)
		}
	}
	zhtest.AssertTrue(t, found)
}

func TestGaugeVec_Concurrent(t *testing.T) {
	reg := NewRegistry()
	g := reg.Gauge("concurrent_gauge", "label")

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g.WithLabelValues("same").Inc()
		}()
	}
	for i := 0; i < 25; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g.WithLabelValues("same").Dec()
		}()
	}
	wg.Wait()

	families := reg.Gather()
	var found bool
	for _, f := range families {
		if f.Name == "concurrent_gauge" {
			found = true
			zhtest.AssertEqual(t, 1, len(f.Metrics))
			// 50 increments - 25 decrements = 25
			zhtest.AssertEqual(t, float64(25), f.Metrics[0].Gauge)
		}
	}
	zhtest.AssertTrue(t, found)
}

func TestHistogramVec_Concurrent(t *testing.T) {
	reg := NewRegistry()
	h := reg.Histogram("concurrent_histogram", []float64{0.1, 0.5, 1.0}, "label")

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(val float64) {
			defer wg.Done()
			h.WithLabelValues("same").Observe(val)
		}(float64(i%100) / 100.0)
	}
	wg.Wait()

	families := reg.Gather()
	var found bool
	for _, f := range families {
		if f.Name == "concurrent_histogram" {
			found = true
			zhtest.AssertEqual(t, 1, len(f.Metrics))
			zhtest.AssertEqual(t, uint64(100), f.Metrics[0].Histogram.Count)
		}
	}
	zhtest.AssertTrue(t, found)
}

func TestCounter_CardinalityLimit(t *testing.T) {
	reg := NewRegistry(RegistryConfig{MaxCardinality: new(3)}).(*registry)
	c := reg.Counter("limited_counter", "label")

	// Add 3 unique values (at limit)
	c.WithLabelValues("a").Inc()
	c.WithLabelValues("b").Inc()
	c.WithLabelValues("c").Inc()

	families := reg.Gather()
	var initialCount int
	for _, f := range families {
		if f.Name == "limited_counter" {
			initialCount = len(f.Metrics)
		}
	}
	zhtest.AssertEqual(t, 3, initialCount)

	// Add 4th value - should evict oldest ("a")
	c.WithLabelValues("d").Inc()

	families = reg.Gather()
	var finalCount int
	var hasA, hasD bool
	for _, f := range families {
		if f.Name == "limited_counter" {
			finalCount = len(f.Metrics)
			for _, m := range f.Metrics {
				if m.Labels["label"] == "a" {
					hasA = true
				}
				if m.Labels["label"] == "d" {
					hasD = true
				}
			}
		}
	}
	zhtest.AssertEqual(t, 3, finalCount)
	zhtest.AssertFalse(t, hasA)
	zhtest.AssertTrue(t, hasD)
}

func TestGauge_CardinalityLimit(t *testing.T) {
	reg := NewRegistry(RegistryConfig{MaxCardinality: new(2)}).(*registry)
	g := reg.Gauge("limited_gauge", "label")

	// Add 2 unique values (at limit)
	g.WithLabelValues("x").Set(1)
	g.WithLabelValues("y").Set(2)

	// Add 3rd value - should evict oldest ("x")
	g.WithLabelValues("z").Set(3)

	families := reg.Gather()
	var hasX, hasZ bool
	for _, f := range families {
		if f.Name == "limited_gauge" {
			for _, m := range f.Metrics {
				if m.Labels["label"] == "x" {
					hasX = true
				}
				if m.Labels["label"] == "z" {
					hasZ = true
				}
			}
		}
	}
	zhtest.AssertFalse(t, hasX)
	zhtest.AssertTrue(t, hasZ)
}

func TestHistogram_CardinalityLimit(t *testing.T) {
	reg := NewRegistry(RegistryConfig{MaxCardinality: new(2)}).(*registry)
	h := reg.Histogram("limited_histogram", []float64{0.1, 0.5}, "method")

	// Add 2 unique values (at limit)
	h.WithLabelValues("GET").Observe(0.05)
	h.WithLabelValues("POST").Observe(0.3)

	// Add 3rd value - should evict oldest ("GET")
	h.WithLabelValues("PUT").Observe(0.2)

	families := reg.Gather()
	var hasGet, hasPut bool
	for _, f := range families {
		if f.Name == "limited_histogram" {
			for _, m := range f.Metrics {
				if m.Labels["method"] == "GET" {
					hasGet = true
				}
				if m.Labels["method"] == "PUT" {
					hasPut = true
				}
			}
		}
	}
	zhtest.AssertFalse(t, hasGet)
	zhtest.AssertTrue(t, hasPut)
}

func TestRegistry_DifferentMetricsDifferentLimits(t *testing.T) {
	// Create two registries with different cardinality limits
	reg1 := NewRegistry(RegistryConfig{MaxCardinality: new(5)}).(*registry)
	reg2 := NewRegistry(RegistryConfig{MaxCardinality: new(2)}).(*registry)

	c1 := reg1.Counter("test_counter", "label")
	c2 := reg2.Counter("test_counter", "label")

	c1.WithLabelValues("a").Inc()
	c1.WithLabelValues("b").Inc()
	c1.WithLabelValues("c").Inc()

	c2.WithLabelValues("x").Inc()
	c2.WithLabelValues("y").Inc()
	c2.WithLabelValues("z").Inc()

	// Both should respect their respective limits
	families1 := reg1.Gather()
	families2 := reg2.Gather()

	for _, f := range families1 {
		if f.Name == "test_counter" {
			// reg1 has limit 5, should have 3 metrics
			zhtest.AssertEqual(t, 3, len(f.Metrics))
		}
	}
	for _, f := range families2 {
		if f.Name == "test_counter" {
			// reg2 has limit 2, should have 2 metrics (evicted oldest)
			zhtest.AssertEqual(t, 2, len(f.Metrics))
		}
	}
}

func TestCounter_CardinalityUnlimited(t *testing.T) {
	// maxCardinality = 0 means unlimited
	reg := NewRegistry(RegistryConfig{MaxCardinality: new(0)}).(*registry)
	c := reg.Counter("unlimited_counter", "label")

	// Add many values
	for i := 0; i < 100; i++ {
		c.WithLabelValues(fmt.Sprintf("value%d", i)).Inc()
	}

	families := reg.Gather()
	for _, f := range families {
		if f.Name == "unlimited_counter" {
			zhtest.AssertEqual(t, 100, len(f.Metrics))
		}
	}
}

// Test SafeRegistry with nil registry
func TestSafeRegistry_Nil(t *testing.T) {
	reg := SafeRegistry(nil)
	zhtest.AssertNotNil(t, reg)

	// All operations should be no-ops and not panic
	c := reg.Counter("test_counter", "label")
	c.WithLabelValues("a").Inc()
	c.Add(5)

	g := reg.Gauge("test_gauge", "label")
	g.WithLabelValues("a").Inc()
	g.Dec()
	g.Set(10)
	g.Add(5)
	g.Sub(2)

	h := reg.Histogram("test_histogram", []float64{0.1, 0.5, 1.0}, "method")
	h.WithLabelValues("GET").Observe(0.5)

	reg.RegisterCollector(&testCollector{})
	reg.UnregisterCollector(&testCollector{})

	families := reg.Gather()
	zhtest.AssertNil(t, families)
}

// Test SafeRegistry with real registry
func TestSafeRegistry_Real(t *testing.T) {
	realReg := NewRegistry()
	reg := SafeRegistry(realReg)

	// Should return the same registry
	zhtest.AssertEqual(t, realReg, reg)

	// Operations should work normally
	c := reg.Counter("test_counter")
	c.Inc()

	families := reg.Gather()
	zhtest.AssertGreater(t, len(families), 0)
}

// Test nopRegistry methods
func TestNopRegistry(t *testing.T) {
	var reg Registry = nopRegistry{}

	// Counter should return nopCounter that can be used without panic
	c := reg.Counter("test", "label")
	c.WithLabelValues("a").Inc()
	c.Add(5)

	// Gauge should return nopGauge
	g := reg.Gauge("test", "label")
	g.WithLabelValues("a").Inc()
	g.Dec()
	g.Set(10)
	g.Add(5)
	g.Sub(2)

	// Histogram should return nopHistogram
	h := reg.Histogram("test", []float64{0.1}, "label")
	h.WithLabelValues("a").Observe(0.5)

	// Collector methods should not panic
	reg.RegisterCollector(&testCollector{})
	reg.UnregisterCollector(&testCollector{})

	// Gather should return nil
	families := reg.Gather()
	zhtest.AssertNil(t, families)
}

// Test MetricType String method
func TestMetricTypeString(t *testing.T) {
	zhtest.AssertEqual(t, "counter", CounterType.String())
	zhtest.AssertEqual(t, "gauge", GaugeType.String())
	zhtest.AssertEqual(t, "histogram", HistogramType.String())
	zhtest.AssertEqual(t, "unknown", MetricType(999).String())
}

// Test gaugeVec Sub method (for completeness)
func TestGaugeVecSub(t *testing.T) {
	reg := NewRegistry().(*registry)
	gv := reg.Gauge("test_gauge", "label").(*gaugeVec)

	// Test Sub on gaugeVec
	gv.Sub(5.0)
}

// Test gauge without labels (gaugeVec with default metric)
func TestGaugeWithoutLabels(t *testing.T) {
	reg := NewRegistry()
	g := reg.Gauge("simple_gauge")

	// Operations on gauge without labels
	g.Inc()
	g.Dec()
	g.Set(42)
	g.Add(8)
	g.Sub(10)

	families := reg.Gather()
	var found bool
	for _, f := range families {
		if f.Name == "simple_gauge" {
			found = true
			zhtest.AssertEqual(t, 1, len(f.Metrics))
			zhtest.AssertEqual(t, 40.0, f.Metrics[0].Gauge)
		}
	}
	zhtest.AssertTrue(t, found)
}

// Test histogram without labels
func TestHistogramWithoutLabels(t *testing.T) {
	reg := NewRegistry()
	h := reg.Histogram("simple_histogram", []float64{0.1, 0.5, 1.0})

	h.Observe(0.3)
	h.Observe(0.7)

	families := reg.Gather()
	var found bool
	for _, f := range families {
		if f.Name == "simple_histogram" {
			found = true
			zhtest.AssertEqual(t, 1, len(f.Metrics))
			zhtest.AssertEqual(t, uint64(2), f.Metrics[0].Histogram.Count)
		}
	}
	zhtest.AssertTrue(t, found)
}
